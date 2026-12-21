# Changelog

All notable changes are listed here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow
[Semantic Versioning](https://semver.org/).

## [Unreleased]

### Added

- Usage data, off unless you turn it on: asked once on first run, with a row in each network's settings to change it. When on, it sends a random install ID, the app's name and version, the device model and Onion version, and which screens you open and for how long. The data passes through Cloudflare; the server keeps the country and not your address. The README's Privacy section says the same.
- The About row opens a screen with the release, device, Onion version and free memory.
- A network that stops by itself is started again, except during a game or twice in 10 minutes; while off, the screen says why it stopped.

### Fixed

- Login changes after a start at boot are saved again.
- WireGuard's log in RAM is trimmed like the others.
- The WireGuard and NetBird screens read their status in the background, so a slow daemon no longer stalls the buttons.
- NetBird: a login finished on the phone after B left its screen is connected and saved.

## [1.4.1] - 2026-12-16

### Fixed

- An HTTPS error caused by the device's clock being behind now says so, with the date the device thinks it is and how to set the clock (MiniDeck 1.3.3).

## [1.4.0] - 2026-11-28

### Added

- Send a screenshot to one of your own devices with Taildrop: open the device in Devices and press A on "Send a screenshot", then pick one from the Screenshots folder, newest first.

### Changed

- MiniDeck 1.3.2.
- The WireGuard screen shows a waiting server's address and when it last answered without cutting them off, and the NetBird screen shows this device's address and name in full.
- Shorter descriptions on the Account tab and the WireGuard screen, so none is cut off.

### Fixed

- The WireGuard screen left a connection to miniscale-wg open every two seconds, in both programs, so they piled up for as long as the screen was open. The NetBird screen left one open after each action. miniscale-wg now also closes idle connections to its proxies and its status socket.
- Importing a WireGuard config while connected no longer says it worked when the new config doesn't connect: it says why.

## [1.3.1] - 2026-11-28

### Changed

- Tailscale 1.104.7 and NetBird 0.84.0, built with Go 1.27.4.

## [1.3.0] - 2026-11-19

### Added

- The status icon in the Onion menu also shows WireGuard and NetBird: white once connected, grey while connecting, orange when NetBird needs a login or is disconnected.
- A on this Miyoo's row in Devices opens its own details: its addresses, its full name on the tailnet and its key expiry.

### Changed

- Tailscale, WireGuard and NetBird free memory sooner (GOGC=50, and a 40 MiB soft limit for Tailscale, high enough that a large tailnet doesn't keep it collecting garbage), so the Miyoo swaps less. GOGC can be set in miniscale.conf.

### Fixed

- After a crash, starting again stops the status icon, port forwarder and saver the last run left behind, instead of running a second set next to them. Only the saver itself is stopped, never another MiniScale command that happens to have its old process number.
- The status icon hides when Tailscale has crashed, instead of staying grey.
- The status icon no longer blinks while Tailscale is slow to answer, as when the Miyoo swaps.
- Switching networks while the boot hook starts one no longer leaves the old one running.
- At boot, NetBird starts only once logged in: before, it ran at every boot with its memory until you logged in.

## [1.2.0] - 2026-11-12

### Added

- Your own server: logging in or adding an account asks for Tailscale or your own server (Headscale or another Tailscale-compatible one), and the Account tab shows each account's server.
- WireGuard: connect to a plain WireGuard server from a `.conf` file, through the same SOCKS5 and HTTP proxies. The config is kept encrypted with the device key.
- NetBird, off by default: its client (0.82.1, built from source with its own root certificates) joins NetBird's cloud or your own server, logging in with a QR code or a setup key. Its state is kept encrypted with the device key. An HTTP proxy is put in front of its SOCKS5 one.
- Settings > Network switches between Tailscale, WireGuard and NetBird (Y does too while MiniScale is off). Every login stays saved.
- While WireGuard or NetBird runs, /tmp/miniscale/routes tells the MiniDeck apps (1.1 and later) what to send through the proxy.

### Changed

- The apps reach WireGuard and NetBird hosts through MiniScale (MiniDeck 1.1.0).

## [1.1.0] - 2026-11-12

### Added

- L2 and R2 jump to the top and the bottom of a list.
- The Devices tab shows how many devices are online, on this Miyoo's row.
- Files arriving by Taildrop are announced at the top of the screen until the next press.
- When Tailscale runs but doesn't answer, MiniScale says so instead of "Off", and A restarts it.

### Changed

- Tailscale 1.104.6, built with Go 1.27.4.

## [1.0.5] - 2026-11-08

### Changed

- Error notices say to try again.
- A logged-out account reads "Not logged in", and an offline device "Offline".
- Grey and red small text is easier to read (MiniDeck 1.0.3).

## [1.0.4] - 2026-11-07

### Fixed

- The status icon no longer draws over the screen while the Onion menu is paused, as when a game or tool started over SSH stops the menu and takes the screen.

## [1.0.3] - 2026-11-03

### Fixed

- Saving a Taildrop file no longer overwrites a file in Media/Taildrop whose name is the new file's name plus `.part` (for example `song.mp3.part` when `song.mp3` arrives).

## [1.0.2] - 2026-11-02

### Fixed

- The on-screen keyboard now shows how to leave it: B on an empty field goes back, and the footer shows B Back, or MENU Cancel once there is text (MiniDeck 1.0.1).

## [1.0.1] - 2026-11-02

### Fixed

- The status icon in the Onion menu used about 3% of the CPU all the time the menu was open, which cost battery. It now checks quickly only right after a button press and just before the menu's once-a-second repaint, and uses about 1%, with no blinking.

## [1.0.0] - 2026-11-02

### Added

- The first release: login by QR code, devices with ping, exit nodes, subnet routes, Tailscale DNS and SSH, shields up, accounts, Taildrop, start at boot, SOCKS5 and HTTP proxies, `miniscale-fwd` port forwards and a status icon in the Onion menu, on Tailscale 1.104.4.

[Unreleased]: https://github.com/zakijss/MiniScale/compare/v1.4.1...HEAD
[1.4.1]: https://github.com/zakijss/MiniScale/compare/v1.4.0...v1.4.1
[1.4.0]: https://github.com/zakijss/MiniScale/compare/v1.3.1...v1.4.0
[1.3.1]: https://github.com/zakijss/MiniScale/compare/v1.3.0...v1.3.1
[1.3.0]: https://github.com/zakijss/MiniScale/compare/v1.2.0...v1.3.0
[1.2.0]: https://github.com/zakijss/MiniScale/compare/v1.1.0...v1.2.0
[1.1.0]: https://github.com/zakijss/MiniScale/compare/v1.0.5...v1.1.0
[1.0.5]: https://github.com/zakijss/MiniScale/compare/v1.0.4...v1.0.5
[1.0.4]: https://github.com/zakijss/MiniScale/compare/v1.0.3...v1.0.4
[1.0.3]: https://github.com/zakijss/MiniScale/compare/v1.0.2...v1.0.3
[1.0.2]: https://github.com/zakijss/MiniScale/compare/v1.0.1...v1.0.2
[1.0.1]: https://github.com/zakijss/MiniScale/compare/v1.0.0...v1.0.1
[1.0.0]: https://github.com/zakijss/MiniScale/releases/tag/v1.0.0
