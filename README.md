# BitCraft Monitor

English | [日本語](README.ja.md)

An unofficial Windows overlay for monitoring your BitCraft accounts through
the [BitCraftSync](https://relay.bitcraftsync.app) community relay. Track
player activity, keep an eye on crafting, gathering and more, and get notified when
something is done.

BitCraft Monitor does not interact with the game client, simulate input, or
require a game login. It uses the same public relay data available to browser
clients.

![BitCraft Monitor showing two accounts](resources/screenshot.png)

## Install

1. Open [GitHub Releases](https://github.com/hu-ja-ja/BitCraft_Monitor/releases).
2. Under the latest release's "Assets", download
   `bitcraft-monitor-setup-<version>-amd64.exe`.
3. Run the downloaded file and follow the on-screen instructions.
4. When the app opens, add the player name you want to monitor in Settings.

Installed builds automatically receive updates from signed GitHub releases.

**If Windows shows a warning on first launch**

The app is not signed with Windows Authenticode, so Microsoft Defender
SmartScreen may show "Windows protected your PC". Select "More info" and then
"Run anyway" to launch it.

**Requirements**

- Windows 10 or 11.
- BitCraft running in borderless or windowed mode. Exclusive fullscreen is
  not supported.
- A player name to add in Settings.

On first launch, the app downloads approximately 11 MB of static game data
(recipes, items, buildings, placeables, resources and buffs) from the relay
and caches it locally. Subsequent launches use the cache and refresh it when
outdated. Until
the data is available, the overlay displays IDs instead of names.

**Local files**

- Settings: `%APPDATA%\BitCraft Monitor\config.json`
- Cached data: `%LOCALAPPDATA%\BitCraft Monitor`
- Logs: `%APPDATA%\BitCraft Monitor\logs\monitor.log`

## Features

### Account monitoring

- Monitor multiple accounts across one or more relay regions in a single
  panel.
- View each account's online status, health, satiation and stamina.
- See current crafting projects and their progress.
- See building and terraforming progress.
- See gathering nodes and their health.
- Track active buffs, their remaining time and effect details on hover.
- Monitor passive crafting jobs grouped by city, with a per-account list window
  opened from the card's All button.

### Overlay

- Lock the panel so that only the unlock button responds to clicks, keeping
  the game playable underneath.
- Show any player card in a separate window without a header.

### Notifications

- Get notified when HP drops by a set share of max HP.
- Get notified when stamina is full.
- Get notified when satiation drops below a set share of max satiation.
- Get notified when a passive craft finishes.
- Get notified when a craft finishes.
- Get notified when building or terraforming finishes.
- Get notified when a gathering node is depleted.
- Get notified when travel ends, with a configurable minimum travel distance.
- Get notified when an account stays idle with no movement, work or other
  activity for a set time. Natural stamina and HP recovery count only while
  the matching buff is active, and knocked-out time counts from when the
  account is knocked out. Idle snooze reminders can repeat the notification
  every 30 seconds up to 10 times while the same idle spell continues. Idle
  notifications are off by default.
- Get notified when one of your accounts spawns a Geode, Magnetic Rock,
  Trophy Fish, Gypsite Pit, Mud Hole or another extraction spawn. A shared
  spawn filter lets you choose which spawns alert you. Spawn alerts are off
  by default.
- Click a notification to bring the corresponding game window to the
  foreground.
- If window focusing is disabled or no matching window is found, the overlay
  is shown instead.
- Review this session's notifications in a separate history window whose
  text follows the interface language. Each account can be hidden from the
  history.

### Localization

- Switch the interface between English and Japanese.
- Display game content names using official game translations, independently
  of the interface language.

## Window matching

When a notification is clicked, BitCraft Monitor attempts to find the
corresponding game window. Matching is performed in the following order:

1. **Window key:** An optional per-account setting matched against the Windows
   user name or Sandboxie sandbox name.
2. **Native instance ID:** A `bitcraft-preview` instance whose config entity
   ID matches the account, then its configured Windows user is matched to the
   game process.
3. **Native instance nickname:** A `bitcraft-preview` instance whose nickname
   matches the player name, then its configured Windows user is matched to the
   game process.
4. **Sandboxie name:** A sandbox whose name matches the player name.
5. **Unclaimed window:** The only game window not already claimed by another
   tracked account, when multiple windows are open.
6. **Single window fallback:** The only open game window, when this is the
   only tracked account online.

## Differences from BitJita's Player Dashboard

[BitJita](https://bitjita.com)'s Player Dashboard is a browser page for checking
health, stamina, base stats, regeneration, combat values and profession power.
BitCraft Monitor does not reimplement the Player Dashboard; it is an overlay
that stays on screen during play so you can see changes.

Health and stamina values overlap, but BitCraft Monitor shows them continuously.

- Check the current state of multiple accounts across multiple regions in one
  panel without opening a browser. When locked, clicks pass through to the game
  underneath.
- Get notified when crafting or building finishes, a gathering node is depleted,
  stamina is full, HP drops, travel ends, or an account stays idle, and click a
  notification to bring the corresponding game window to the foreground.
- See current activity such as crafting progress, building and terraforming,
  gathering node health and remaining buff time. When stamina or a similar
  pause stops the work, it stays displayed with progress from other players
  until the character moves.

## Documentation

Detailed documentation lives in [docs/](docs/) and at the
[documentation site](https://hu-ja-ja.github.io/BitCraft_Monitor/).

- [Notification Reference](docs/notifications.mdx)
- [Display and Window Reference](docs/display.mdx)
- [Settings, Filters, and Persistence](docs/settings.mdx)
- [Data, Network, and Local Files](docs/data-and-privacy.mdx)
- Developer deep dives: [State and Events](docs/dev/state-and-events.mdx),
  [Relay Engine](docs/dev/relay-engine.mdx),
  [Static Data](docs/dev/static-data.mdx),
  [Adding a Feature](docs/dev/adding-features.mdx)

## Development

Requires Windows and [mise](https://mise.jdx.dev/) for the pinned Go
(1.27.5) and Rust toolchains. The relay backend is a Rust native module built
by MyGo and loaded from Go.

```sh
mise install
mise run dev
```

Other development commands:

```sh
mise run test
mise run build   # Production build under build/windows-amd64/
```

## Acknowledgements

- [BitCraftSync](https://relay.bitcraftsync.app) provides the public player
  lookup, region information and live game data.
- [Brico CDN](https://cdn.brico.app) mirrors BitCraft's official localization
  CSVs used for translated names.

BitCraftSync is community-operated, so availability depends on the relay.

## Limitations

- Game data is derived from the relay's tables. Game patches that change table
  or column structures may break parts of the display until the app is
  updated.
- The overlay shows current crafting, gathering, building and terraforming
  details. Attacking, stunned and knocked out are shown as a status like
  walking and idle; other player actions are not currently displayed.
- Buffs use generic Lucide icons matched to the game's icon codes rather than
  the game's original artwork.
- English names are used when a game translation is unavailable or the mirror
  is outdated.
- Public craft projects (`craft_set_public`) and claim-wide views are not
  currently supported.
- Windows Authenticode signing is not configured.

## Licenses

BitCraft Monitor is licensed under the Mozilla Public License 2.0 (see
`LICENSE`).

Third-party components:

- [MyGo](https://github.com/egoist/mygo) - MIT License
- Rust crates used by the backend (see the in-app licenses view) - MIT / Apache-2.0 / BSD / Unicode-3.0 and other permissive licenses
- [Lucide](https://lucide.dev/) - ISC License
- [golang.org/x/sys](https://pkg.go.dev/golang.org/x/sys) - BSD 3-Clause License
- Go standard library - BSD 3-Clause License

BitCraft is a game by Clockwork Labs. This project is not affiliated with or
endorsed by Clockwork Labs or the BitCraftSync maintainers.
