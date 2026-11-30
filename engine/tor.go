package engine

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"time"

	"golang.org/x/net/proxy"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
	"gvisor.dev/gvisor/pkg/waiter"
)

const torDNS = "https://cloudflare-dns.com/dns-query"

// FetchFilter sends an explicit filter refresh through the same private Tor socket.
func (s *Session) FetchFilter(url string) ([]byte, error) {
	if s.tor == nil {
		return nil, fmt.Errorf("Tor is unavailable")
	}
	ctx, cancel := context.WithTimeout(s.ctx, 90*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil || req.URL.Scheme != "https" {
		return nil, fmt.Errorf("invalid HTTPS URL")
	}
	resp, err := s.tor.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("filter service returned %d", resp.StatusCode)
	}
	const max = 8 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if len(body) > max {
		return nil, fmt.Errorf("filter is too large")
	}
	return body, err
}

type torRoute struct {
	Resolver
	ctx    context.Context
	socket string
	client *http.Client
	slots  chan struct{}
}

// Keep the Unix connection so a TCP FIN can close one direction of a stream
// while the other direction still carries the site's reply.
type socketDialer struct {
	net.Dialer
	conn net.Conn
}

func (d *socketDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	conn, err := d.Dialer.DialContext(ctx, network, address)
	d.conn = conn
	return conn, err
}

func (r *torRoute) dial(ctx context.Context, network, address string) (net.Conn, error) {
	socket := &socketDialer{Dialer: net.Dialer{Timeout: 25 * time.Second}}
	dialer, err := proxy.SOCKS5("unix", r.socket, nil, socket)
	if err != nil {
		return nil, err
	}
	if _, err := dialer.(proxy.ContextDialer).DialContext(ctx, network, address); err != nil {
		return nil, err
	}
	return socket.conn, nil
}

func (s *Session) enableTor(path string) error {
	s.tor = &torRoute{Resolver: s.resolve, ctx: s.ctx, socket: path, slots: make(chan struct{}, 192)}
	s.tor.client = &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport:     &http.Transport{DialContext: s.tor.dial, ForceAttemptHTTP2: true, IdleConnTimeout: 45 * time.Second},
	}
	s.resolve = s.tor
	if err := s.network.SetPromiscuousMode(1, true); err != nil {
		return fmt.Errorf("Tor interface: %v", err)
	}
	if err := s.network.SetSpoofing(1, true); err != nil {
		return fmt.Errorf("Tor return route: %v", err)
	}
	s.network.AddRoute(tcpip.Route{Destination: header.IPv6EmptySubnet, NIC: 1})
	forwarder := tcp.NewForwarder(s.network, 0, cap(s.tor.slots), s.tor.forwardTCP)
	s.network.SetTransportProtocolHandler(tcp.ProtocolNumber, forwarder.HandlePacket)
	return nil
}

// Android's network resolver is never used by this mode. Hostnames in the DoH
// connection are passed to the SOCKS server, including its initial lookup.
func (r *torRoute) Forward(query []byte) []byte {
	ctx, cancel := context.WithTimeout(r.ctx, 18*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, torDNS, bytes.NewReader(query))
	if err != nil {
		return nil
	}
	req.Header.Set("Content-Type", "application/dns-message")
	req.Header.Set("Accept", "application/dns-message")
	resp, err := r.client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 65536))
	if err != nil || len(body) > 65535 {
		return nil
	}
	return body
}

func (r *torRoute) forwardTCP(request *tcp.ForwarderRequest) {
	id := request.ID()
	ip, ok := netip.AddrFromSlice(id.LocalAddress.AsSlice())
	if !ok || !ip.Unmap().IsGlobalUnicast() || ip.Unmap().IsPrivate() || r.ctx.Err() != nil {
		request.Complete(true)
		return
	}
	select {
	case r.slots <- struct{}{}:
		defer func() { <-r.slots }()
	default:
		request.Complete(true)
		return
	}
	ctx, cancel := context.WithTimeout(r.ctx, 25*time.Second)
	dst := net.JoinHostPort(ip.String(), strconv.Itoa(int(id.LocalPort)))
	remote, err := r.dial(ctx, "tcp", dst)
	cancel()
	if err != nil {
		request.Complete(true)
		return
	}
	defer remote.Close()
	var queue waiter.Queue
	ep, epErr := request.CreateEndpoint(&queue)
	request.Complete(epErr != nil)
	if epErr != nil {
		return
	}
	local := gonet.NewTCPConn(&queue, ep)
	defer local.Close()
	stop := context.AfterFunc(r.ctx, func() { local.Close(); remote.Close() })
	defer stop()
	done := make(chan struct{})
	go func() {
		_, err := io.Copy(remote, local)
		if half, ok := remote.(interface{ CloseWrite() error }); ok && err == nil {
			half.CloseWrite()
		} else {
			remote.Close()
		}
		close(done)
	}()
	_, err = io.Copy(local, remote)
	local.CloseWrite()
	if err != nil {
		local.Close()
	}
	<-done
}
