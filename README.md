# QuietDNS

QuietDNS blocks known ad and tracker domains across apps and browsers on most modern Android phones and tablets. Its optional Tor mode lets you reach blocked websites in your usual browser using the free Tor network. Both modes work without root, an account, or a subscription.

The APK requires **Android 10 or later** with a **64-bit operating system** (ARM64 or x86_64).

**[Download QuietDNS 1.1 for Android (APK)](https://github.com/touseefeli/QuietDNS/releases/download/v1.1/QuietDNS-1.1.apk)** · [Release notes and checksum](https://github.com/touseefeli/QuietDNS/releases/tag/v1.1)

## Install on Android

1. Download the APK to your device, open it, and choose **Install** or **Update**. If Android asks, allow installation from the app you used to open the file.
2. Open **QuietDNS**, tap **Turn on protection**, and approve Android’s VPN connection request. The notification permission enables a persistent pause control.
3. When the home screen shows **Active**, browse normally. **Activity** lists recent blocks. Tap an entry to allow a domain, or manage it under **Rules**.
4. Use **Rules → Check for updates** to refresh the bundled filter. The last valid list stays available offline.

## Open a blocked website

1. On **Home**, tap **Connection mode → Tor**. If protection is paused, tap **Turn on protection**.
2. Wait for **Tor ready**, then open the site in your usual browser. To verify the route, open **Connection mode → Check Tor in your browser**. [Tor connection check](https://check.torproject.org/)
3. If Tor stays at a low percentage or cannot connect, choose **Tor with Snowflake** or **Tor with obfs4**. Both bridge options are built in. Give a bridge a few minutes to connect.

**DNS filtering** is the default, including when upgrading from 1.0. Select it to return to ordinary browsing with ad blocking. **Pause protection** disconnects the VPN. Tor can be slower for streaming, and some sites decline Tor connections. Use HTTPS when visiting sites over Tor.

<p>
  <img src="docs/screenshots/protection.png" width="245" alt="QuietDNS protection is active. It shows eight blocked requests out of nineteen and the HaGeZi Light filter.">
  <img src="docs/screenshots/allowed-domains.png" width="245" alt="The Allowed domains screen shows example.org as a personal exception.">
</p>

The bundled filter includes 84,901 domain rules. The screenshots show a custom rule for `example.org` used to test blocking and allowing the same domain on an Android 15 emulator.

## Coverage and privacy

In **DNS filtering** mode, only queries to the virtual DNS server enter QuietDNS. That server handles A and AAAA questions over UDP or TCP. Allowed queries use Android’s resolver on the current underlying network, and apps connect to websites directly.

In **Tor** and **bridge** modes, QuietDNS routes IPv4 and IPv6 TCP connections from VPN-covered apps through a bundled Tor client. It checks DNS against your rules first and sends allowed queries to Cloudflare using DNS over HTTPS through Tor. The VPN holds the routes while Tor connects or retries. Non-DNS UDP traffic is dropped, so apps that require UDP, such as some games or calling apps, may be unable to connect. QuietDNS uses a private socket on the device and contacts entry relays or bridges over your underlying network.

Matching domains and their subdomains receive NXDOMAIN locally. Personal allow rules take priority in every mode.

Ads served from domains an app also needs for content, including many video ads, can still appear. An app’s own encrypted resolver, a hardcoded address, or an overriding Private DNS configuration can bypass this filter. If counters stay at zero, check custom Private DNS on the phone and Secure DNS in the browser. Android supports one active VPN per profile. Its “Block connections without VPN” setting can prevent ordinary connections in DNS filtering mode.

The app stores personal rules, a downloaded filter, and daily aggregate counters on the phone. Up to 30 recent blocked domains are held in process memory. When you tap **Check for updates**, the app downloads the list from HaGeZi on GitHub. Tor modes use the active Tor connection for that download. Tor’s own guard and directory state is stored in private app storage.

## Build from source

Open this folder in Android Studio with JDK 17 and Android SDK Platform 35 and Build Tools 35.0.0 installed. The Gradle wrapper pins Gradle 8.11.1. The engine AAR is included for ARM64 and x86_64. On the first build, Gradle downloads the Tor Project’s Android Expert Bundle 16.0.3 for both architectures and verifies each archive against its pinned SHA-256 checksum. [Tor Project archive and checksums](https://archive.torproject.org/tor-package-archive/torbrowser/16.0.3/)

- Run `./gradlew :app:assembleDebug` to build an installable development APK under `app/build/outputs/apk/debug/`.
- Use Android Studio’s **Generate Signed App Bundle or APK** to produce a release signed with your own key. Android updates require the same signing key as the installed copy.
- To run packet and DNS tests, use `cd engine && go test ./...` with Go 1.26.
- To rebuild the included AAR, set `ANDROID_HOME` to the SDK and `ANDROID_NDK_HOME` to NDK 28.2.13676358, install JDK 17 and Go 1.26, and put the Go tool binary directory on PATH. Run these commands from the engine folder.

```sh
go install golang.org/x/mobile/cmd/gomobile@v0.0.0-20261117202452-47699113848a
go install golang.org/x/mobile/cmd/gobind@v0.0.0-20261117202452-47699113848a
gomobile bind -target=android/arm64,android/amd64 -androidapi 29 -ldflags='-s -w' -o ../app/libs/engine.aar .
```

## Licenses and sources

QuietDNS is licensed under GPL version 3. The bundled HaGeZi Light list is distributed verbatim under GPL version 3, including its version and attribution header. The modifiable list is in `app/src/main/assets/light.txt`. [HaGeZi DNS blocklists](https://github.com/hagezi/dns-blocklists)

The packet engine uses gVisor’s Apache-2.0-licensed TCP/IP implementation and Go libraries. Engine notices are in `app/src/main/assets/ENGINE-NOTICES.txt`. DM Sans is included under the SIL Open Font License in `app/src/main/assets/FONT-LICENSE.txt`. The licenses are also accessible from the app’s information button.

Tor, Lyrebird, and the built-in bridge settings come from the Tor Project’s Android Expert Bundle. Gradle packages the upstream license notices with the app. [Tor Expert Bundle](https://www.torproject.org/download/tor/) · [Tor Browser build sources](https://gitlab.torproject.org/tpo/applications/tor-browser-build) · [Lyrebird sources](https://gitlab.torproject.org/tpo/anti-censorship/pluggable-transports/lyrebird)
