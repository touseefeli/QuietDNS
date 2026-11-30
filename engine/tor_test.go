package engine

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
	"golang.org/x/sys/unix"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv6"
)

// The fixture accepts only the test destinations. A missing socket must never
// send either DNS or site traffic to the physical network.
func serveTestSOCKS(c net.Conn, origin string, streams *atomic.Int32) {
	defer c.Close()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	head := make([]byte, 4)
	if _, err := io.ReadFull(c, head[:2]); err != nil || head[0] != 5 {
		return
	}
	if _, err := io.ReadFull(c, make([]byte, int(head[1]))); err != nil {
		return
	}
	c.Write([]byte{5, 0})
	if _, err := io.ReadFull(c, head); err != nil || head[1] != 1 {
		return
	}
	var host string
	switch head[3] {
	case 1, 4:
		n := 4
		if head[3] == 4 {
			n = 16
		}
		ip := make(net.IP, n)
		if _, err := io.ReadFull(c, ip); err != nil {
			return
		}
		host = ip.String()
	case 3:
		if _, err := io.ReadFull(c, head[:1]); err != nil {
			return
		}
		name := make([]byte, int(head[0]))
		if _, err := io.ReadFull(c, name); err != nil {
			return
		}
		host = string(name)
	default:
		return
	}
	if _, err := io.ReadFull(c, head[:2]); err != nil {
		return
	}
	dst := net.JoinHostPort(host, strconv.Itoa(int(binary.BigEndian.Uint16(head[:2]))))
	success := []byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 0}
	switch dst {
	case "cloudflare-dns.com:443", "raw.githubusercontent.com:443":
		upstream, err := net.Dial("tcp", origin)
		if err != nil {
			return
		}
		defer upstream.Close()
		c.Write(success)
		go io.Copy(upstream, c)
		io.Copy(c, upstream)
	case "203.0.113.8:443", "[2001:db8::8]:443":
		streams.Add(1)
		c.Write(success)
		io.Copy(c, c)
	case "203.0.113.9:443":
		c.Write(success)
		request, err := io.ReadAll(c)
		if err == nil && string(request) == "request" {
			io.WriteString(c, "reply after FIN")
		}
	}
}

func TestTorPacketRouting(t *testing.T) {
	var dohQueries, streams atomic.Int32
	origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/filter.txt" {
			io.WriteString(w, "ads.example\n")
			return
		}
		if r.Method != "POST" || r.URL.Path != "/dns-query" || r.Header.Get("Content-Type") != "application/dns-message" {
			http.Error(w, "unexpected query", 400)
			return
		}
		wire, err := io.ReadAll(r.Body)
		if err != nil {
			return
		}
		var m dnsmessage.Message
		if m.Unpack(wire) != nil || len(m.Questions) != 1 {
			http.Error(w, "invalid", 400)
			return
		}
		dohQueries.Add(1)
		m.Response = true
		m.Answers = []dnsmessage.Resource{{Header: dnsmessage.ResourceHeader{Name: m.Questions[0].Name, Class: dnsmessage.ClassINET, TTL: 10}, Body: &dnsmessage.AResource{A: [4]byte{203, 0, 113, 8}}}}
		ans, _ := m.Pack()
		w.Header().Set("Content-Type", "application/dns-message")
		w.Write(ans)
	}))
	defer origin.Close()
	path := filepath.Join(t.TempDir(), "tor.sock")
	fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_DGRAM|unix.SOCK_NONBLOCK, 0)
	if err != nil {
		t.Fatal(err)
	}
	physical := new(testResolver)
	server, err := StartTor(fds[0], "192.0.2.53", physical, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(server.Close)
	client := packetClient(t, fds[1])
	tr := server.tor.client.Transport.(*http.Transport)
	fixtureTLS := origin.Client().Transport.(*http.Transport).TLSClientConfig
	tr.TLSClientConfig = &tls.Config{RootCAs: fixtureTLS.RootCAs, ServerName: "example.com", MinVersion: tls.VersionTLS12}
	dns, err := gonet.DialUDP(client.network, nil, &tcpip.FullAddress{NIC: 1, Addr: tcpip.AddrFrom4([4]byte{192, 0, 2, 53}), Port: 53}, ipv4.ProtocolNumber)
	if err != nil {
		t.Fatal(err)
	}
	defer dns.Close()
	ask := func(name string) dnsmessage.Message {
		t.Helper()
		dns.SetDeadline(time.Now().Add(4 * time.Second))
		wire := packed(t, queryFor(t, name, dnsmessage.TypeA))
		if _, err := dns.Write(wire); err != nil {
			t.Fatal(err)
		}
		b := make([]byte, 1500)
		n, err := dns.Read(b)
		if err != nil {
			t.Fatal(err)
		}
		return decoded(t, b[:n])
	}
	dial := func(ip net.IP, proto tcpip.NetworkProtocolNumber) (net.Conn, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		return gonet.DialContextTCP(ctx, client.network, tcpip.FullAddress{NIC: 1, Addr: tcpip.AddrFromSlice(ip), Port: 443}, proto)
	}
	if m := ask("news.example."); m.RCode != dnsmessage.RCodeServerFailure {
		t.Fatal(m)
	}
	if c, e := dial(net.IPv4(203, 0, 113, 8).To4(), ipv4.ProtocolNumber); e == nil {
		c.Close()
		t.Fatal("connected without Tor")
	}
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		for {
			c, err := listener.Accept()
			if err != nil {
				return
			}
			go serveTestSOCKS(c, origin.Listener.Addr().String(), &streams)
		}
	}()
	if m := ask("ads.example."); m.RCode != dnsmessage.RCodeNameError || dohQueries.Load() != 0 {
		t.Fatal(m)
	}
	if m := ask("news.example."); m.RCode != dnsmessage.RCodeSuccess || len(m.Answers) != 1 || dohQueries.Load() != 1 {
		t.Fatal(m)
	}
	if list, err := server.FetchFilter("https://raw.githubusercontent.com/filter.txt"); err != nil || string(list) != "ads.example\n" {
		t.Fatalf("filter refresh returned %q, %v", list, err)
	}
	quic, err := gonet.DialUDP(client.network, nil, &tcpip.FullAddress{NIC: 1, Addr: tcpip.AddrFrom4([4]byte{203, 0, 113, 8}), Port: 443}, ipv4.ProtocolNumber)
	if err != nil {
		t.Fatal(err)
	}
	defer quic.Close()
	quic.SetDeadline(time.Now().Add(200 * time.Millisecond))
	if _, err := quic.Write([]byte("UDP")); err != nil {
		t.Fatal(err)
	}
	if _, err := quic.Read(make([]byte, 64)); err == nil {
		t.Fatal("unexpected reply to non-DNS UDP")
	}
	for _, ip := range []net.IP{net.IPv4(203, 0, 113, 8).To4(), net.ParseIP("2001:db8::8")} {
		proto := tcpip.NetworkProtocolNumber(ipv4.ProtocolNumber)
		if ip.To4() == nil {
			proto = ipv6.ProtocolNumber
		}
		c, err := dial(ip, proto)
		if err != nil {
			t.Fatal(err)
		}
		c.SetDeadline(time.Now().Add(4 * time.Second))
		msg := []byte("web traffic")
		if _, err := c.Write(msg); err != nil {
			t.Fatal(err)
		}
		b := make([]byte, len(msg))
		if _, err := io.ReadFull(c, b); err != nil || !bytes.Equal(b, msg) {
			t.Fatal(string(b), err)
		}
		c.Close()
	}
	if streams.Load() != 2 || physical.calls != 0 {
		t.Fatalf("proxy streams %d, physical DNS queries %d", streams.Load(), physical.calls)
	}
	c, err := dial(net.IPv4(203, 0, 113, 9).To4(), ipv4.ProtocolNumber)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(4 * time.Second))
	if _, err := io.WriteString(c, "request"); err != nil {
		t.Fatal(err)
	}
	if err := c.(*gonet.TCPConn).CloseWrite(); err != nil {
		t.Fatal(err)
	}
	if reply, err := io.ReadAll(c); err != nil || string(reply) != "reply after FIN" {
		t.Fatalf("half-closed stream returned %q, %v", reply, err)
	}
}
