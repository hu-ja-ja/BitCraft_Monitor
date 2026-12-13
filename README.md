# BitCraft Monitor

Unofficial, read-only BitCraft monitor for Windows. A small native overlay
that follows your accounts on the [BitCraftSync](https://relay.bitcraftsync.app)
community relay and notifies you when something finishes.

This is a prototype. It does not touch the game client, send input, or need
a game login: it reads the same public relay data a browser can read.

## Features

- Multiple accounts, in one or more relay regions; the panel grows to show
  them all, then scrolls when the screen runs out
- Online state, health, stamina, the craft project or gathering node you are
  working on right now (with its progress), passive crafts and travel
- Desktop notifications for stamina recovery, finished passive queues,
  finished craft projects, depleted gathering nodes and finished travel
- Frameless, semi-transparent, always-on-top panel; every visible card and
  the header drag the window
- Click-through lock leaves only the unlock button interactive; when
  unlocked, transparent gaps and empty areas still pass clicks to the game
- Tray icon, opacity, always-on-top and position settings
- English and Japanese UI (MyGo ARB catalogs; adding a language is a JSON file)
- No WebView: the UI is drawn natively by [MyGo](https://github.com/egoist/mygo)

Public project tracking, region-wide overviews, a signed installer and
auto-updates are not part of this prototype yet.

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
buildings) from the relay and trims it to a local cache. Later starts load
the cache and only refresh it when it is old.

## Data source and limits

- Region names, peer lookup and the relay port map come from the
  BitCraftSync HTTPS API.
- Live rows come from one WebSocket subscription per relay region. The app
  only subscribes to its accounts, their current player action, their own
  passive crafts and craft projects, the buildings those crafts use, and the
  gathering node currently being extracted.
- The relay is a community service. The app caches HTTP results, opens one
  long-lived connection per region, backs off on failure and never logs
  relay credentials.
- Game data changes with patches. Table or column changes can break parts of
  the display until the app is updated.
- Item, recipe and building names are the game's English names.

## Known gaps

- The shared game data is fetched at first start; the overlay shows IDs
  until it arrives.
- The current craft shows its recipe, project progress and building. A
  gathering action shows the node's health. Attacks and the other player
  actions are not shown.
- Public craft projects (`craft_set_public`) and claim-wide views are not
  implemented.
- The native switches and sliders keep the toolkit's rounded controls; the
  panel, cards and bars are square.
- Authenticode signing, the signed updater and CI/release automation are
  intentionally left out of this prototype.

## Licenses

BitCraft Monitor is licensed under the Mozilla Public License 2.0 (see
`LICENSE`). Third-party code:

- [MyGo](https://github.com/egoist/mygo) - MIT License
- [coder/websocket](https://github.com/coder/websocket) - ISC License
- Go standard library - BSD 3-Clause License

BitCraft is a game by Clockwork Labs. This project is not affiliated with or
endorsed by Clockwork Labs or the BitCraftSync maintainers.
