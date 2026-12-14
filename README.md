# BitCraft Monitor

Unofficial, read-only BitCraft monitor for Windows. A small native overlay
that follows your accounts on the [BitCraftSync](https://relay.bitcraftsync.app)
community relay and notifies you when something finishes.

This is a prototype. It does not touch the game client, send input, or need
a game login: it reads the same public relay data a browser can read.

## Features

- Multiple accounts, in one or more relay regions; the panel grows to show
  them all, then scrolls when the screen runs out
- Online state, health, stamina, active buffs with timers and effect
  details on hover, the craft project or gathering node you are working on
  right now (with its progress), passive crafts and travel
- Offline players can be shown explicitly or hidden completely
- Item, resource, recipe, building, creature and buff names can follow the
  game's official translations, independently of the UI language
- Desktop notifications for stamina recovery, finished passive queues,
  finished craft projects, depleted gathering nodes and finished travel.
  Clicking a notification brings that account's BitCraft window to the
  front (toggleable in Settings); if no window can be matched, the overlay
  is shown instead. Windows are told apart by the local Windows user that
  owns the process (bitcraft-preview native instances, matched via its
  config entity ID or nickname) or by Sandboxie sandbox name. An account's
  optional Window key in Settings overrides the automatic match (the
  Windows user name the game runs under, e.g. Owner for a directly
  launched client). A window no other tracked account claims, and the
  only open window when this account is the sole one online, are used
  as fallbacks.
- Frameless, semi-transparent, always-on-top panel; every visible card and
  the header drag the window
- Click-through lock leaves only the unlock button interactive; when
  unlocked, transparent gaps and empty areas still pass clicks to the game
- Tray icon, opacity, always-on-top and position settings
- English and Japanese UI (MyGo ARB catalogs; adding a language is a JSON file)
- No WebView: the UI is drawn natively by [MyGo](https://github.com/egoist/mygo)
- Signed auto-updates from GitHub releases for installed builds

Public project tracking and region-wide overviews are not part of this
prototype yet.

## Requirements

- Windows 10 or 11
- [mise](https://mise.jdx.dev/) for the pinned Go toolchain (1.27.5)
- BitCraft in borderless or windowed mode. Exclusive fullscreen overlays do
  not work.

## Run

```sh
mise install
mise run dev
```

Add a player by name in Settings. The relay lookup is public; no credentials
are stored. The account, language and panel settings live in
`%APPDATA%\BitCraft Monitor\config.json`; downloaded game data and schemas
live in `%LOCALAPPDATA%\BitCraft Monitor`; logs are in
`%APPDATA%\BitCraft Monitor\logs\monitor.log`.

## Build and test

```sh
mise run test
mise run build   # MyGo production build under build/windows-amd64/
```

The first start downloads about 11 MB of static game data (recipes, items,
buildings, buffs and creatures) from the relay and trims it to a local cache.
Later starts load the cache and only refresh it when it is old.

## Release

Updates are signed with the MyGo update keys kept outside the repository:
`mygo-update.key` (Ed25519) and `mygo-update-ml-dsa-65.key`. Set their
contents as `MYGO_UPDATER_PRIVATE_KEY` and
`MYGO_UPDATER_PRIVATE_KEY_ML_DSA_65`, bump `version` in `mygo.json` with a
matching section in `CHANGELOG.md`, then either push a matching tag such as
`v0.2.0` or run `mise run release` locally (needs a signed-in `gh`). Both
create a draft GitHub release with the installer, update archive and
manifest; review it and publish. The repository must be public for
installed builds to read the release feed. The GitHub Actions workflow uses
the same two keys from the repository secrets.

## Data source and limits

- Region names, peer lookup and the relay port map come from the
  BitCraftSync HTTPS API.
- Live rows come from one WebSocket subscription per relay region. The app
  only subscribes to its accounts, their current player action, their own
  passive crafts and craft projects, their active buffs, the buildings those
  crafts use, the gathering node being extracted and the creature being
  attacked.
- The relay is a community service. The app caches HTTP results, opens one
  long-lived connection per region, backs off on failure and never logs
  relay credentials.
- Game name translations are the game's own localization CSVs, mirrored by
  the community CDN `cdn.brico.app`. They are downloaded on demand and cached
  under `%LOCALAPPDATA%\BitCraft Monitor`; they are not bundled with the app.
  A missing or stale mirror falls back to English.
- Game data changes with patches. Table or column changes can break parts of
  the display until the app is updated.
- Buff icons are generic Lucide symbols matched to the game's icon code, not
  the game's own artwork.

## Known gaps

- The shared game data is fetched at first start; the overlay shows IDs
  until it arrives.
- The current craft shows its recipe, project progress and building. A
  gathering action shows the node's health. An attack shows the target
  creature's name; the other player actions are not shown.
- Buffs show a generic icon, name, effect details on hover and remaining
  time. The game's own buff artwork is not used.
- The translation CSVs are a community mirror. New strings from a game patch
  fall back to English until the mirror updates.
- Public craft projects (`craft_set_public`) and claim-wide views are not
  implemented.
- The native switches and sliders keep the toolkit's rounded controls; the
  panel, cards and bars are square.
- Authenticode signing is intentionally left out of this prototype.

## Licenses

BitCraft Monitor is licensed under the Mozilla Public License 2.0 (see
`LICENSE`). Third-party code:

- [MyGo](https://github.com/egoist/mygo) - MIT License
- [coder/websocket](https://github.com/coder/websocket) - ISC License
- [Lucide](https://lucide.dev/) - ISC License
- golang.org/x/sys - BSD 3-Clause License
- Go standard library - BSD 3-Clause License

BitCraft is a game by Clockwork Labs. This project is not affiliated with or
endorsed by Clockwork Labs or the BitCraftSync maintainers.
