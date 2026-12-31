# BitCraft Monitor Architecture

BitCraft Monitor is a native Windows overlay for watching BitCraft accounts
through the [BitCraftSync](https://relay.bitcraftsync.app) community relay.
The application is a Go/[MyGo](https://github.com/egoist/mygo) desktop
process with a Rust native backend. The Go side owns windows, preferences,
and notification policy; the Rust side owns every relay connection, the
SpacetimeDB protocol, live row state, and game-data parsing.

This document is the map: where the relay boundary is, which layer owns what,
how a relay row becomes an overlay frame or a Windows notification, and which
invariants cross the Go/Rust and process boundaries.

New to the codebase? Read **At a Glance**, **Native Boundary**, and **Runtime
Model** first. The rest is reference.

Module-level comments are the detailed reference for each file. This document
covers the boundaries between them. When a boundary changes, update this file
in the same change.

Diagrams are for relationships a table cannot show. Do not add one just to
decorate. If you move a thread, a native callback, a relay connection, or a
cache, update the corresponding diagram or table in the same change.

## Snapshot

This table is the state this document describes. If the code has moved on,
check it against `go.mod`, `mise.toml`, `mygo.json`, and
`internal/backend/rust/Cargo.toml` before trusting the details.

| Item | Value |
| --- | --- |
| Code state | Commit [`76d6f650`](https://github.com/hu-ja-ja/BitCraft_Monitor/commit/76d6f650), 2026-12-30 |
| Application version | `1.0.0`, from `mygo.json` |
| UI and process | Go `1.27.5`, MyGo `v1.0.0-beta.19` |
| Backend | Rust `1.100.1`, `cdylib` crate `backend`, tokio 1 |
| Relay protocol | SpacetimeDB v2 BSATN, `v2.bsatn.spacetimedb`, `compression=None`; schema query `version=9` |
| Platform | Windows 10 and 11, x64 (`x86_64-pc-windows-msvc`) |

## Overview

### Purpose

- Keep several accounts, including accounts in different relay regions,
  visible in one small always-available overlay.
- Show live health, stamina, satiation, current work, passive crafts,
  placeables, buffs, and travel without interacting with the game client.
- Turn relay changes into useful Windows notifications, with per-account
  policy, filters, history, and an optional game-window focus action.
- Keep relay traffic proportional to what the user actually displays or
  monitors, and keep the UI independent of relay latency and reconnects.

### What This Document Covers

- The Go, native-module, and Rust boundaries.
- Relay connections, subscription planning, local row state, and derived
  account views.
- The thread and callback model, including the sub-second frame loop.
- Static game data, localization, notification routing, and game-window
  matching.
- Persistence, trust boundaries, updates, and test seams.

Feature scope and installation instructions live in [README.md](README.md)
and [README.ja.md](README.ja.md). Repository-specific development and release
notes live in [AGENTS.md](AGENTS.md). User-visible changes live in
[CHANGELOG.md](CHANGELOG.md).

### Architecture Non-Goals

- Reading game memory, injecting into the game, logging into a game account,
  or automating gameplay.
- Reimplementing BitCraft, BitCraftSync, or BitJita's browser dashboards.
- Providing a general-purpose SpacetimeDB SDK or a stable public backend API.
- Claim-wide views, public craft projects (`craft_set_public`), or an
  authenticated game client.
- Cross-platform product support. Small non-Windows stubs keep some Go code
  testable, but Windows is the shipping platform.

## At a Glance: Where the Relay Boundary Is

If you remember one thing: **the Go UI never talks to BitCraftSync**. It calls
`bitcraft.Hub`, which calls the generated native binding, and only the Rust
crate speaks HTTPS, WebSocket, SQL-shaped subscriptions, or BSATN.

The converse is also important: **the Rust backend never decides what the user
should see or be told about**. It produces account views and notification
candidates. Go owns display switches, thresholds, filters, cooldowns,
localized text, history, toasts, and window focus.

There are deliberately two data channels, not one:

- **Pull for frames:** Go calls `Snapshot()` every 250 ms. The answer is a
  complete, consistent view for that frame. `Catalog()` is pulled only when
  the snapshot's `CatalogVersion` changes.
- **Push for changes:** Rust calls `onEvents` with notification candidates,
  `onAccounts` when the persisted account list changes, and `onLog` for
  diagnostics. An event is not yet a notification; Go still has to apply the
  user's policy.

| Layer | Code | Knows the relay protocol? | Owns user policy? |
| --- | --- | --- | --- |
| Windows UI and product behavior | root package `main` | No | Yes |
| UI-facing domain adapter | `internal/bitcraft` | No | Typed views only |
| Native contract and generated binding | `internal/backend` | ABI types only | No |
| Relay engine | `internal/backend/rust` | Yes, the only place | No |
| UI strings | `locales` | No | Presentation only |

## Layer Architecture

```text
package main (Go: windows, preferences, notification policy)
├── internal/bitcraft (Go: Hub facade, typed snapshots, Static catalog)
│   └── internal/backend (Go native contract + generated MyGo binding)
│       └── internal/backend/rust (cdylib: tokio relay engine)
│           ├── HTTPS: relay API and schemas
│           ├── WSS: idc-global and idc-<region> subscriptions
│           └── HTTPS: Brico localization CSVs
├── locales (MyGo i18n source and generated catalog)
└── Windows / MyGo (windows, tray, updates, toasts, foreground focus)
```

Only the Rust branch talks to game-data services. MyGo's updater is a separate
application-update path; it is not a relay client.

| Component | Role | Main dependencies |
| --- | --- | --- |
| Root package `main` | Process lifecycle, MyGo views and signals, overlay and auxiliary windows, settings, notification policy and history, toast COM activation, game-window matching, Steam launch-option integration, and application logging. | MyGo, `internal/bitcraft`, `golang.org/x/sys`, `go-toast` |
| `internal/bitcraft` | UI-facing `Hub` facade. Converts native values into Go types, converts Unix microseconds and milliseconds into `time.Time`/`time.Duration`, rebuilds the `Static` catalog when its version changes, and contains display-only catalog helpers. | `internal/backend`, standard library |
| `internal/backend` | The native-module contract: `Backend`, its argument/result types, and `//mygo:native`. `backend_native.go` is generated and loads the platform implementation. | MyGo native runtime |
| `internal/backend/rust` | One tokio runtime and the `Hub`: account/region supervision, relay HTTP and WebSocket clients, schema-driven BSATN decoding, subscription reconciliation, row stores, derived views and events, static data, translation, and cache files. | tokio, reqwest, tokio-tungstenite, native-tls, serde, csv |
| `locales` | English and Japanese UI messages. `catalog_gen.go` is generated from the JSON sources. | MyGo i18n generation |

### Dependency Rules

- Dependencies point inward. `main` imports `internal/bitcraft`;
  `internal/bitcraft` imports `internal/backend`; the Rust crate implements
  that contract. Nothing in the backend imports the UI.
- `internal/bitcraft` contains no relay I/O and no MyGo UI code. The root
  package contains no BSATN, schema, or subscription construction.
- Rust knows nothing about `config.json`, MyGo windows, Windows users,
  Sandboxie, toast activation, or notification thresholds.
- Generated files are not edited by hand: `internal/backend/backend_native.go`,
  `internal/backend/rust/src/mygo.rs`, and `locales/catalog_gen.go`. Regenerate
  them through MyGo. `mygo.rs` is excluded from `cargo fmt` so it remains the
  generator's output.
- Handwritten Rust uses no `unsafe`. Native FFI `unsafe` is confined to the
  generated `mygo.rs`; on the Go side, direct Win32/COM code is confined to
  Windows-specific files.
- Cache formats belong to the layer that writes them: Rust owns static data,
  schemas, and game-text caches; Go owns `config.json`, its log, and the
  embedded notification icon.

## Native Boundary

### The Contract

`internal/backend/backend.go` is the contract. The Rust `make_backend` factory
returns the implementation, and MyGo generates both sides of the ABI.

| Method or callback | Meaning |
| --- | --- |
| `Start` | Starts one backend `Hub` with a cache directory, user agent, initial accounts, and the three callbacks. Returns the closer that stops it. Starting again stops the previous hub. |
| `Snapshot` | Returns the current complete frame: server-adjusted time, aggregate relay state and ping, static-data state, catalog version, and one `AccountView` per tracked account. |
| `Catalog` | Returns the current localized, flat game-data catalog. It can be large, so Go does not call it every frame. |
| `Accounts` | Returns the ordered source-of-truth account list, including region, asset regions, and window key. |
| `AddAccount`, `RemoveAccount`, `MoveAccount`, `SetAccountWindowKey` | Changes tracking. Every persisted change also goes through `onAccounts`. |
| `SetFetch` | Narrows optional table groups. Settings made before `Start` are retained and applied to the eventual hub. |
| `SetGameLocale` | Changes the language of game-content names, independently of the UI language. Also retained before `Start`. |
| `SetPingIntervalMillis` | Sets the WebSocket ping cadence. Also retained before `Start`. |
| `Search` | Searches players through the relay HTTP API. It is a blocking native call with a Go context, so the UI invokes it on a goroutine. |
| `onEvents` | Pushes notification candidates after live row changes. |
| `onAccounts` | Pushes the complete ordered account list after additions, removals, reordering, window-key edits, profile corrections, or region/asset-region changes. |
| `onLog` | Maps Rust diagnostics into Go `slog` levels. |

`Snapshot` and `Catalog` before `Start` return empty/default values. Search
before `Start` returns no players.

### Boundary Invariants

- Entity, building, target, and account IDs are `uint64` at the ABI. They do
  not pass through a floating-point JSON number.
- Absolute times crossing the ABI are Unix microseconds in `int64` fields
  (`NowMicros`, `EtaMicros`, `EndsAtMicros`, `IdleSinceMicros`). Remaining
  durations are integer milliseconds. `internal/bitcraft` performs the
  conversion; the boundary does not use `time.Time`.
- `backend.Event` carries no timestamp. Rust detects a transition; Go records
  when the corresponding notification is accepted.
- `Event` is a candidate, not a command to show a toast. Enabling, throttling,
  filtering, wording, and persisting a notification are not backend concerns.
- `Catalog` is a flat ABI-friendly projection. Go turns it into the map-based
  `Static` view used by cards, filters, and history. `CatalogVersion` changes
  whenever the base data or its translated view is rebuilt.
- Go callbacks may read `Snapshot`, `Catalog`, and `Accounts` again. The live
  integration test deliberately exercises that reentrancy. Go recovers panics
  around native callbacks instead of letting one cross the FFI boundary.
- The Go overlay loop wraps snapshot acquisition in `bitcraft.Guard`: a bad
  frame costs that frame, not the process. The guard is not used to hide a
  partially rendered UI frame on the main thread.

### What the Go Facade Owns

`internal/bitcraft.Hub` is intentionally thin:

- Start/stop ownership and callback registration.
- Native-to-UI type conversion, including optional actions, travel, buffs,
  passive crafts with city and region labels, placeables, and idle timestamps.
- A versioned, atomically published `Static` cache. A snapshot with a new
  catalog version triggers one `Catalog()` call and one map rebuild without
  holding the cache lock during the build; subsequent frames and `Static()`
  reads reuse the published view without another native snapshot.
- Player-search and account operations exposed in the types the UI uses.
- Game-locale validation and display names for player action types.

It does not maintain a second live row store. The Rust region stores are the
only live state.

## Rust Relay Engine

### Hub and Task Ownership

`make_backend` builds a multi-thread tokio runtime named `bitcraft-backend`.
`NativeBackend` retains the current `Hub` and pre-start options. `Hub` owns:

- the ordered accounts and their current/asset regions;
- region endpoints and display names;
- the `Fetch` table-group selection;
- one `RegionShared` per needed region and the global-connection state;
- base and localized static-data views, translation state, and catalog
  version;
- the server-clock offset, ping interval, traffic counters, and stop signal;
- the three callbacks into Go.

The bootstrap starts static-data refresh, region synchronization, the global
connection, metadata/profile/usage loops, and clock maintenance. `sync_regions`
creates, updates, or stops region tasks as accounts and fetch options change.

| Rust module | Responsibility |
| --- | --- |
| `lib.rs` | Native factory, tokio runtime, pre-start options, contract dispatch, and ignored live tests. |
| `hub.rs` | Account/region lifecycle, snapshots, static-data and translation views, clock offset, periodic metadata and profile refresh. |
| `region.rs` | Region/global connection loops, query planning, update application, derived-set retention, reconnect backoff, and region migration. |
| `query.rs` | Additive query-set state machine, per-set row ownership, merged row views, and subscription traffic accounting. |
| `protocol.rs` | Minimal v2 BSATN WebSocket client and message encoding/decoding. |
| `schema.rs` | SATS-JSON parsing, type resolution, structural signatures, and disk/memory schema cache. |
| `bsatn.rs`, `value.rs` | Primitive BSATN reading and the dynamic row/value representation. |
| `store.rs` | Subscribed rows plus craft, sticky-work, completion, stamina, and idle memory. |
| `derive.rs` | `AccountView` construction and row-transition notification detection. |
| `game.rs`, `model.rs` | Static game-data types, action constants, row keys, and shared game rules. |
| `static_parse.rs` | Descriptor queries, static parsing, cache compatibility/staleness, and catalog generation. |
| `translate.rs` | Official localization CSVs and relay translation corrections. |
| `api.rs` | Relay metadata, player search/profile, and timestamp sampling. |
| `traffic.rs` | Per-connection, per-query-set, and per-table byte/operation accounting. |
| `mygo.rs` | Generated ABI glue. Never edited manually. |

### Relay HTTP and WebSocket Endpoints

The relay base is fixed: `https://relay.bitcraftsync.app` and
`wss://relay.bitcraftsync.app:<port>`. There is no user-supplied relay URL.

| Data | Endpoint or connection | Caching and refresh |
| --- | --- | --- |
| Region ports | `GET /health` | Six-hour in-memory cache; `3000 + region` fallback for known regions if unavailable. A changed port restarts that region connection. |
| Region names | `GET /leaderboard/options` | Six-hour in-memory cache; periodic metadata refresh. |
| Player search | `GET /player?name=...` | Sixty-second in-memory cache, bounded result list. Go additionally rate-limits user searches. |
| Player profile | `GET /player/{entity_id}` | Sixty-second in-memory cache; startup and 30-minute profile refresh correct names and regions. |
| Schema | `GET /v1/database/{db}/schema?version=9` on the region port | `schema_<db>.json`, fresh for six hours; 120-second fetch timeout; stale cache is a fallback on fetch/parse failure. |
| Live region rows | `wss://.../v1/database/idc-<region>/subscribe?compression=None` | One supervised WebSocket per needed region. |
| Global account/translation rows | `wss://...:3000/v1/database/idc-global/subscribe?compression=None` | One supervised global WebSocket. |
| Server clock | `GET /v1/database/{db}/unstable/timestamp` | Five samples; lowest-RTT sample wins. |
| Official game text | `https://cdn.brico.app/I18N/<locale>.csv` | `game_text_<locale>.csv`, seven-day freshness, 8 MiB response cap, stale-cache/English fallback. |

The relay `Api` client sends the application user agent and
`x-app-identifier: BitCraft_Monitor`. WebSocket connections send the user
agent and require `Sec-WebSocket-Protocol: v2.bsatn.spacetimedb`.
Localization downloads also send the user agent.

Client-to-server frames are bare BSATN. Server-to-client frames start with a
compression tag and only tag `0` (`None`) is accepted. Subscription rows use
the v2 row-size hints; `craft_event` is treated as an event table rather than
cached state. The implementation does not advertise or decode compressed
frames.

### Schema and Decode Failure

The schema is required to decode rows; it is not compiled into the app.
`SchemaCache` shares parsed schemas by database and file stamp, and keeps the
JSON on disk so restarts do not require a fetch. Its structural signature
ignores region-specific type-reference numbering and is used to decide whether
cached static data was parsed from the same table/column shapes.

A frame decode error or an unsupported compression tag invalidates both the
memory and disk schema cache before reconnecting. A rejected required region
query set (`player:` or `assets:`) does the same. An optional derived query
rejection is logged and that exact desired query is not retried in a loop;
the rest of the view remains usable.

### Subscription Planning

Each region computes a desired map of **logical key to SQL queries**. The
initial connection subscribes only to base sets:

- `player:<id>` for live players: player, stamina, mobile entity, stats,
  action, mounting, active buffs, craft events, and optionally health and
  satiation;
- `assets:<id>` for passive crafts and placeables owned by the account;
- `spawns` for the configured extraction-spawn descriptors when spawn alerts
  are enabled.

Once every base set has applied, the region replaces its `Store`, marks itself
live, and requests clock synchronization. Subsequent planning derives more
sets from actual rows:

- `placeable-timers:<owner>` for timers of owned placeables;
- `building:<id>` for buildings used by passive or active crafting;
- `claim:<id>` for the claims of buildings used by passive crafting, so their
  city names are available for grouping;
- `target:extract:<id>`, `target:build:<id>`, and
  `target:terraform:<id>` for the current action's target;
- narrowed `progressive_action_state` queries using known project IDs,
  recipe fallbacks, and tracked owners.

`Fetch` flags remove groups the UI does not need. Go computes those flags from
both global preferences and per-account overrides, so hiding health or
disabling a notification also reduces relay traffic. Spawn alerts imply the
placeable data needed to classify them.

The config keeps active per-account overrides separate from disabled saved
overrides. Turning custom settings off restores global behavior without
discarding the saved values; reset and account removal clear both.

`QueryState` reconciles desired sets additively:

- A replacement keeps the old set active until the new set has applied, then
  retires the old one. A target does not disappear just because its query was
  rewritten.
- Rows are owned by sets and merged by table/key and sequence. Removing one
  set deletes a row only when no other active set owns it.
- `craft_event` rows are forwarded once as events and never enter the cached
  row view.
- Pending replacements do not stack; the next reconciliation catches up to
  the latest desired query.
- Derived target/building/claim/timer sets remain for a 15-second grace period
  after they disappear from the desired map. This avoids unsubscribe/subscribe
  churn while actions and sticky work are changing.

Live updates are applied only after the initial snapshot. Action, asset,
building, sticky-work, and completion changes can trigger another
reconciliation.
Connections use jittered exponential backoff from five seconds to one minute;
a connection that stayed healthy for 30 seconds resets the backoff. Disconnects
clear live/synced state and reset stale stamina cycles on the next snapshot.

### Global Connection and Region Migration

The global connection has three jobs:

1. Subscribe to `user_state` for tracked accounts to learn their identities.
2. Use those identities to subscribe to `user_region_state`, which reports the
   current region.
3. Subscribe to `translation_corrections` for the selected non-English game
   locale.

A region transfer can delete and reinsert `user_state`, so a delete alone does
not discard a known identity. Region updates from this live connection take
precedence over a conflicting profile result for five minutes; the periodic
profile API remains a fallback and also refreshes usernames.

When an account changes region, the old region becomes an **asset region**
while passive crafts or growing placeables still need watching there. If both
passive and placeable tracking are off, those extra subscriptions stop but the
stored asset-region IDs are retained: an empty hidden store cannot prove the
assets are gone. With tracking on, IDs are pruned once no active assets
remain. Vitals and current work come from the main region; passive crafts and
placeables are merged from the main and asset-region stores. Persisted account
order and region changes flow back through `onAccounts`.

### Store and Derived Account Views

Each region `Store` holds subscribed rows by table/key plus the memory that is
not present as a current relay row:

- recent craft-project associations and completion timestamps;
- sticky work, which keeps a paused job visible while the player has not moved;
- stamina-low state and activity/stamina/health-change timestamps used by idle
  detection.

A batch produces before/after changes for `derive`. `build_account_view` then
constructs a UI-ready view from the current rows and static data: online and
connection state, vitals and maxima, current action and progress, placeables,
active buffs, travel, the account's position in small hex tile offset
coordinates, attack/stun/knocked-out state, and `IdleSince`. Travel
is walking while a valid move action leg (`PlayerMove` or `DeployableMove`,
including any deployable passenger) is within a three-second visibility grace,
or `mobile_entity_state` locations changed in consecutive updates (including
mounted movement); continuous movement reports the last location-update time
as its end so stopping uses the same Go grace path. A single location jump
such as mounting or teleporting is not movement. Passive
crafts from the main and asset-region stores are merged by city, recipe, and
status, and carry their city ID, city name, and region. City names come from
the craft building's `claim_entity_id` and the subscribed `claim_state` row.
The Go card preview merges status rows per city and recipe, while the
per-account passive window keeps them separate.

`detect_events` turns row transitions into notification candidates for stamina,
health, satiation, passive crafts, placeables, crafting, gathering, building,
and terraforming. `detect_spawns` handles new extraction-spawn rows. Completion
clears sticky work. The initial snapshot establishes state rather than
replaying a burst of completion notifications.

Idle time uses server-adjusted time and the store's activity memory. Movement,
work, attacks, travel grace, and qualifying regeneration reset or suppress it;
stun and knocked-out states have their own rules. This is why Go can detect an
idle threshold even when no new relay row arrives.

### Static Game Data and Localization

Static descriptors are split into seven independently versioned parts:
`items`, `places`, `world`, `construction`, `recipes`, `spawns`, and
`buff_origins`. A refresh opens a temporary subscription connection and
subscribes all pending parts. Each part is merged and saved as soon as it
applies, so a later failed part does not discard earlier progress.

The cache stores the canonical base data, not the localized copy. A part is
stale when it is incomplete, its parser version changed, its schema signature
changed, or it is seven days old. The static loop checks periodically, uses a
six-hour cadence after success, backs off after failures, and rate-limits
failed attempts with the `static-attempt` marker. `static.json` is written via
a temporary file and rename. If no base has ever loaded, a refresh failure is
reported as `StaticFailed`; otherwise the existing base remains available
while more parts load or refresh fails.

`static_base` and `static_view` are separate. The view applies, in order:

1. relay `translation_corrections` for the selected locale;
2. the official localization CSV mirrored by Brico CDN;
3. the original English source string.

A locale change starts an asynchronous load and increments a sequence so a
late response for an older locale cannot overwrite the current one. Any base
or translation rebuild produces a new view and increments `CatalogVersion`.
Go then rebuilds its `Static` catalog. English names and numeric IDs remain
available when game data or translations are missing.

### Server Time

SpacetimeDB v2 `TransactionUpdate` has no transaction timestamp. The backend
samples `unstable/timestamp` five times and keeps the offset from the sample
with the lowest round-trip time, using the request midpoint as local time.
Sync is requested after initial region/global state applies, retried after
failure, and refreshed when stale. `server_now()` is local Unix time plus this
offset; derived ETAs, grace periods, and idle timestamps use it. A changed
offset rebases idle clocks rather than creating a false idle spell.

## Runtime Model

### Threads and Executors

| Executor | Owns | Never does |
| --- | --- | --- |
| MyGo main thread | Windows, tray, views and `ui.Signal` state, settings application, history, notification badges, Go-side travel/idle/buff-end detection, and game-window focus. | Relay WebSocket/HTTP work, BSATN decoding, blocking player search. |
| Go overlay-loop goroutine | 250 ms snapshot ticker and 50 ms badge ticker; native `Snapshot()` calls guarded against panics. | Mutate main-thread UI state directly. |
| Go modifier-poll goroutine | System-wide polling of the temporary unlock modifiers, keyboard card gestures, side mouse buttons, and window-switch input; posts held-state changes and actions to the main thread. | Mutate UI, input regions, or window state directly. |
| Go search goroutine | One blocking native search with a 25-second context timeout. | Touch search signals until `mygo.RunOnMain`. |
| Rust tokio multi-thread runtime | Hub tasks, region/global connections, static refresh, HTTP calls, stores, and event detection. | Call Win32/MyGo directly; persistence and notification policy stay in Go callbacks. |
| Toast worker goroutine, locked to one OS thread | WinRT COM-apartment toast sending from a bounded queue. | Relay work or UI rendering. |
| Windows toast activator callback | Parses the toast's account argument and schedules the click action on the main thread. | Persist state or perform relay work. |

The UI updates by message passing. The overlay loop takes a snapshot on its
goroutine and posts a closure with `mygo.RunOnMain`; that closure updates
signals and performs the time-driven notification checks. The same rule
applies to search results, history insertion, and toast clicks.

### Message Flow

| From | To | Message |
| --- | --- | --- |
| MyGo UI | `bitcraft.Hub` | Account operations, fetch/locale/ping settings, search |
| Overlay loop | `bitcraft.Hub` | `Snapshot`; `Catalog` when the version changes |
| `bitcraft.Hub` | Rust `Hub` | Generated MyGo native calls |
| Rust `Hub` | `bitcraft.Hub` | `onEvents`, `onAccounts`, `onLog` |
| Go app | MyGo main thread | `RunOnMain` closures for signals, history, and card/window actions |
| Go app | Toast worker | `toastJob` on a channel of capacity 32; a full queue drops the new toast and logs it |
| Toast activator | Go app | `account=<entity_id>` launch argument |
| Go app | Windows | Toast XML, overlay show, or game-window activation |

### Process Lifecycle

Two headless startup modes are handled before the single-instance lock.
`--launch-game <game> [args...]` is BitCraft's Steam launch command: a
windowless Monitor process starts BitCraft as its child, starts the normal
Monitor process through the local WMI service so it stays outside Steam's
process tree, and waits for the game so Steam's running state and playtime
match the game without the UI keeping the game marked as running or receiving
its overlay. `--remove-steam-launch`, used by the uninstaller, restores the
Steam launch options without opening any window.

1. `main` takes the single-instance lock before creating any overlay, tray, or
   notification stream. A second launch focuses the existing overlay.
2. It resolves the per-user config/cache directories, opens the log, loads and
   normalizes `config.json`, creates account signals, and constructs the
   native backend facade.
3. `main` registers the updater plugin. `App.start` applies the locale and
   sets up toast registration, the overlay, detached player cards, and the
   tray; it starts the backend with the saved accounts, applies initial fetch
   flags, game locale, and ping interval, and starts the overlay loop, focus
   watcher, shortcuts, and modifier polling.
4. `App.start` opens the notification history when history-open-on-start is
   enabled. With no accounts, Settings opens automatically.
5. Quit persists pending preferences, cancels the app context, stops the
   native hub, and closes the log. Hub and region stop signals end their tasks
   and close connections.

`BITCRAFT_DEBUG` switches the log to debug level. The version shown in the UI
is read from the embedded `mygo.json`, which is also the packager's version
source.

### Window and Preference Model

The overlay is a 400-pixel-wide, frameless, transparent, non-resizable window
that skips the taskbar. Its height follows laid-out content. MyGo `StateKey`s
restore window state for the overlay, Settings, notification history, each
account's passive-craft window, and each detached player card.

The overlay does not rely on a rectangular click target. Its input region is
rebuilt from the header, visible account cards, empty state, and footer so
transparent gaps pass through to the game. Locking reduces input to the unlock
button; the history and passive-craft windows follow the same rule. Tray click
toggles overlay visibility and the tray/right-click menu provides the remaining
process actions.

While the configured temporary-unlock modifier is held, locked windows are
temporarily unlocked (input regions and locked controls follow the held state
without changing the saved lock). The two card actions each store an input
separately from that modifier: a keyboard shortcut or mouse button. Holding the
unlock modifier and pressing the configured input focuses the game window for
the card under the cursor or moves that card to its own window and back. Mouse
buttons delivered to a window use its pointer events; keyboard and side-button
gestures are polled system-wide, then mapped to a card only in the topmost app
window under the cursor. The Settings recorder displays the composed gesture,
offers only unlock keys that do not conflict with another input, and pauses
global shortcut registration while recording.
When a left click is assigned, a transparent card layer keeps it from moving
the overlay, while controls inside the card retain their ordinary clicks.
Global shortcuts (overlay, Settings, notification history, lock, and one
shortcut per tracked player) are registered through MyGo's `GlobalShortcut`;
their accelerators, the unlock modifier, and the card gesture inputs live in
`config.json`.
Choosing None disables the unlock modifier, and clearing a card input disables
that action. A failed global shortcut registration is reported under the
affected action rather than retried.

A separate window-switch shortcut cycles through the game windows of tracked
accounts in account order while a BitCraft window is in the foreground. It
remembers the last window it switched to and advances from there, falling back
to the active window and then to the first; with no foreground BitCraft window
it does nothing. The shortcut may be a keyboard accelerator or a mouse button
(including the side buttons). The modifier-poll goroutine checks it
system-wide, so a keyboard shortcut is not intercepted outside BitCraft, and
each press triggers once without repeating while held. Left, right, and middle
mouse buttons require a modifier, while the side buttons may be used alone; Mouse4
and Mouse5 also match the keyboard's browser back and forward keys, which
MyGo reports as the same key events. A held middle mouse button is released
with a synthetic middle-up before activation, so the next window does not
inherit a camera-drag press from focus sync. Its input, like the other
shortcuts, is stored in `config.json` and recorded in the Shortcuts tab;
recording clears the armed input until it ends.

The history and passive-craft windows restore their height through their
`StateKey` and resize only from a bottom knob that is hidden while locked. Each
account's passive-craft window opens from the card's list button, follows the
always-on-top and lock settings, and closes when the account is removed or
passive-craft display is turned off. It reads the full account list, so hiding
offline accounts does not close it.

A player card can also be shown in its own headerless window. The saved
detached-account list, each account's Settings switch, and the right-click
card menu share one state; a detached player leaves the overlay list and gets a
fixed-width, content-height window that follows the always-on-top and opacity
settings. Its card drags the window, and the window stays open regardless of the
hide-offline setting. While locked it takes no input, since it has no header to
hold an unlock button. Its position lives in MyGo's `StateKey`, and only
account removal or returning it to the overlay closes it.

Settings are signals. A watcher applies side effects only when values change:
window behavior, locale, fetch narrowing, ping cadence, notification badge
state, and persistence. Slider-like writes are coalesced for 300 ms and
flushed on quit. Settings account rows use a stable projection rather than the
per-second `AccountView`, so timers do not rebuild a row while the user types
or drags it. Player card rows likewise compare only structural `AccountView`
fields and read changing values such as timers, progress, health, and stamina
live from the snapshot, so a card field shown in the UI must belong to one
side or the other.

The ping display uses a five-second interval; the normal interval is 30
seconds. Health and satiation alert state is cleared when both display and
notification needs for that table are switched off, preventing an old episode
from being re-armed by stale state.

## Data Flows

### Player Search and Account Changes

Search requires at least two characters. Go allows one running lookup plus
one queued lookup and at most one new lookup per second, with a 25-second
timeout. A sequence number discards results for an older field value. Rust
caches search responses for 60 seconds and bounds the returned list.

Adding a player inserts its entity ID, username, and region into the Rust
account list, synchronizes region tasks, and emits `onAccounts`; Go writes the
list to `config.json`. Remove and reorder follow the same persistence path.
Window-key edits persist without changing relay queries. Profile and global
region updates use the same callback, so restarts retain corrected regions and
asset regions.

### Region Connection and Frame Production

```mermaid
sequenceDiagram
  autonumber
  participant G as Go app
  participant H as Rust Hub
  participant R as Region task
  participant S as BitCraftSync relay

  G->>H: Start(accounts, callbacks)
  H->>R: sync_regions
  R->>S: GET schema?version=9 (cache when fresh)
  R->>S: WSS subscribe, v2 BSATN, compression=None
  R->>S: Subscribe base query sets
  S-->>R: SubscribeApplied rows
  R->>R: Merge owned rows and replace Store when base is complete
  R->>H: Mark live and request clock sync
  loop every 250 ms
    G->>H: Snapshot()
    H->>R: Derive views from main + asset-region stores
    H-->>G: Snapshot and CatalogVersion
    G->>G: Convert and publish on MyGo main thread
  end
  S-->>R: TransactionUpdate
  R->>R: Apply diff, detect candidates, replan derived sets
  R-->>G: onEvents(candidates)
  Note over R,S: A replacement query set applies before its old set retires
```

`Snapshot()` builds all accounts against one server-adjusted `now`. Aggregate
relay state is live only when every needed region connection is live,
reconnecting when a needed region is down, and connecting otherwise. The
displayed ping is the slowest live region. Go converts the result and updates
visible accounts;
accounts with no data remain visible as connecting even when offline players
are hidden.

### Notification Routing

Rust supplies candidates from row transitions. Go additionally derives three
kinds from consecutive snapshots because no single row transition expresses
them:

- **Travel done:** the walking state ends, followed by a two-second grace
  period so resumed movement does not produce a false arrival. The trip's
  start and arrival positions are compared by hex distance in small hex tiles
  against the account's minimum travel distance; an unmeasured trip still
  notifies.
- **Idle:** `IdleSince` crosses the account's configured duration while the
  account remains online and connected. With idle snooze enabled, the same
  spell repeats every 30 seconds up to 10 times; resumed activity re-arms it,
  a new `IdleSince` restarts it, and a temporary disconnect keeps the record.
- **Buff ended:** a buff disappears between two connected, online snapshots;
  both snapshots must have ready static data so a reload is not mistaken for
  an ending.

The rest of the path is shared:

1. Resolve per-account notification preferences (custom override or global).
2. Apply kind-specific thresholds and shared buff/placeable/spawn filters.
3. If placeable or spawn metadata is not loaded, hold the candidate in a
   bounded queue (64 entries per queue, two-minute TTL) and retry after the
   catalog becomes ready.
4. Apply the per-notification-ID cooldown. A suppressed event produces no
   toast, badge, or history entry.
5. Store a structured `notice` with IDs and values, not just rendered text.
   History can therefore follow later UI-language and game-locale changes.
6. Show a card badge for 20 seconds, prepend to the 500-entry in-memory
   history, and enqueue the Windows toast.

Idle snooze reminders pass through the same cooldown check but are toast-only:
they add no badge or history entry.

```mermaid
sequenceDiagram
  autonumber
  participant R as Rust region task
  participant F as Go bitcraft.Hub
  participant A as Go notification policy
  participant M as MyGo main thread
  participant W as Windows

  R->>F: onEvents(candidate events)
  F->>A: Typed events
  A->>A: Account switches, thresholds, filters
  alt required static metadata is missing
    A->>A: Bounded defer and retry after catalog rebuild
  end
  A->>A: Cooldown and structured notice
  A->>M: Badge and history via RunOnMain
  A->>W: Toast job on locked OS thread
  W-->>M: Toast activator click via RunOnMain
  alt focus enabled and unique game window found
    M->>W: Activate BitCraft.exe
  else otherwise
    M->>W: Show overlay
  end
  Note over A,M: Travel, idle, and buff-end checks compare snapshots on the main thread
```

Toast titles and bodies are XML-escaped. The toast carries only an account
launch argument. The worker drops a new job if the 32-job queue is full, so a
relay burst cannot grow memory without bound. Test notifications from Settings
are not added to history.

### Toast Click and Game-Window Matching

A click resolves the game window at that moment; no HWND is retained as
identity. Enumeration considers visible windows belonging to `BitCraft.exe`,
excludes a MelonLoader console, deduplicates by process, obtains the process
owner from its token, and reads a Sandboxie name from the title. Matching then
runs in this order:

1. The account's explicit window key against Windows username or Sandboxie
   name. An explicit key must match exactly one process; otherwise it is no
   match and the ladder stops.
2. A `bitcraft-preview` native instance whose entity ID matches, followed by
   its configured Windows username.
3. A preview instance whose overlay nickname matches the player name,
   followed by its configured Windows username.
4. A Sandboxie name equal to the player name.
5. Elimination, when more than one candidate window is open: the one window
   not uniquely claimed by another tracked account.
6. The only open game window, when this is the only tracked online account.

Preview configuration is read fresh from
`%LOCALAPPDATA%\BitCraftPreview\config.json`. Only `instance_id`,
`local_username`, `overlay_nickname`, and `entity_id` are decoded; other
contents, including encrypted passwords, are neither used nor persisted.
Ambiguous heuristic matches fall through or fail rather than guessing. Before
activation, the HWND's current PID and executable are checked again so a
recycled handle cannot focus an unrelated process. If focus is disabled, no
unique window is found, or activation fails, the overlay is shown instead.

Activation raises the target asynchronously with `SetWindowPos`, so it does
not wait on the game's message loop or cover the always-on-top overlay. It
then calls `SetForegroundWindow`, using an Alt-key nudge when Windows refuses.
As a last resort it attaches only to the old foreground thread and never to
the target or calls `SetFocus`, which would leave mouse capture on the old
window. It changes window focus only; it does not issue gameplay actions.
Window switching uses the same matching ladder to resolve each tracked
account's window in account order, deduplicates windows by process, and skips
accounts without a match. It activates the next window through the same
activation path.

### Static Data and Deferred Work

At startup, a valid `static.json` immediately supplies base names while the
backend refreshes missing or stale parts. Each successful part updates the
base and current translated view, increments `CatalogVersion`, and saves the
cache. The overlay's next snapshot causes Go to rebuild `Static`.

Spawn and placeable events sometimes arrive before the metadata needed to
classify them. Their deferred queues are flushed on the main thread after
catalog synchronization, then pass through the normal policy path. Entries
that outlive their TTL are dropped instead of producing a stale burst.

## Persistence and Local Data

All paths are per-user. Config and logs use `%APPDATA%`; regenerable caches use
`%LOCALAPPDATA%`.

| Path | Contents | Lifetime and protection |
| --- | --- | --- |
| `%APPDATA%\BitCraft Monitor\config.json` | Tracked accounts and order, regions and window keys, detached player-card accounts, active and disabled per-account notification/display preferences, shared silence filters, panel and history preferences, global and window-switch shortcut inputs, UI and game locales. | `config.go` publishes an immutable snapshot for lock-free reads, serializes updates, clamps values, applies one-time version migrations, and writes a temp file plus rename with three attempts. An unreadable JSON file is renamed to `.bak` before defaults are used. |
| `%APPDATA%\BitCraft Monitor\logs\monitor.log` | Text `slog` output: lifecycle, relay diagnostics, notification and window-focus events, paths and account/window metadata. | Append-only application log; debug level via `BITCRAFT_DEBUG`. Not uploaded by the app. |
| `%LOCALAPPDATA%\BitCraft Monitor\static.json` | Canonical parsed game descriptors and per-part versions, signatures, and fetch times. | Regenerable. Temp file plus rename; seven-day/schema/version staleness rules. |
| `%LOCALAPPDATA%\BitCraft Monitor\schema_<db>.json` | SATS-JSON used to decode one relay database. | Regenerable. Six-hour freshness; stale fallback on fetch failure; deleted on decode failure. |
| `%LOCALAPPDATA%\BitCraft Monitor\game_text_<locale>.csv` | Official game localization mirror for one non-English game locale. | Regenerable. Seven-day freshness, 8 MiB cap, stale/English fallback. |
| `%LOCALAPPDATA%\BitCraft Monitor\static-attempt` | Timestamp of the last failed static refresh attempt. | Regenerable; ten-minute failure throttle. |
| `%LOCALAPPDATA%\BitCraft Monitor\notification-icon.png` | Embedded application icon used by Windows notifications. | Rewritten only when its bytes differ. |
| `%LOCALAPPDATA%\BitCraftPreview\config.json` | Another application's native instance mapping. | Read-only, at toast-click time; only four non-secret fields are decoded. Never written by BitCraft Monitor. |
| `<Steam>\userdata\<account>\config\localconfig.vdf` | Optional BitCraft auto-launch hook in the `LaunchOptions` value of app `3454650`. | Steam owns this file. Monitor edits only that one value in place, only while neither Steam nor BitCraft is running, preserves existing options, writes a temp file plus rename, and keeps a one-time `.bitcraft-monitor.bak` beside it. |

MyGo separately owns its window-state and UI-locale storage through `StateKey`
and `SetLocale`; those files are not application data formats documented here.

Never persisted by this repository: live relay rows and snapshots, search
results, notification history, badges, cooldown maps, toast queue contents, or
HWNDs. History is capped at 500 entries and exists only for the process
lifetime. There are no relay credentials or game passwords to store.

Deleting the cache directory costs names and schema data until they are
fetched again; it does not delete accounts or preferences. Deleting
`config.json` resets tracked accounts and settings.

## Security and Trust Boundaries

This is a monitoring application, not a credential vault. Its primary safety
properties are limited privileges, bounded external input, and avoiding
irreversible actions.

### Invariants

- The app does not log into BitCraft, read game memory, inject code, or issue
  gameplay input. Live game state comes from the same public relay data used
  by browser clients.
- Relay and localization endpoints are fixed HTTPS/WSS hosts with TLS through
  `native-tls`. Users cannot configure an arbitrary subscription server.
- Subscription queries are built from fixed table/column names, numeric
  entity/descriptor IDs, and a game locale selected from a fixed allowlist.
  Player search text is sent as an HTTP query parameter, never as
  subscription SQL.
- Malformed frames fail the connection; decode-class failures invalidate the
  schema cache. Optional subscription failures degrade one derived view rather
  than repeatedly reconnecting everything. Static and translation caches have
  explicit fallback behavior, and localization downloads have a size cap.
- Relay-provided names and messages are data. Toast XML is escaped, and no
  relay value is executed, used as a path, or treated as a native command.
- Window activation uses fresh enumeration and a PID/executable recheck. An
  uncertain match shows the overlay instead of deliberately focusing a random
  window.
- Steam launch integration edits only BitCraft's `LaunchOptions` value in
  each account's `localconfig.vdf` in the current Windows user's normal Steam
  installation (BitCraft Preview's per-user Steam stores and Sandboxie are out of scope),
  refuses to write while Steam or BitCraft is running, rejects existing `%command%` wrappers instead of rewriting them, verifies
  the edited value by re-parsing, and removes only its own hook. The uninstaller
  asks the app to remove the hook before deleting its executable. The Steam
  launch command starts only its own executable through WMI, without a shell;
  WMI launch failure or timeout is reported like a direct start failure.
- Updates for installed builds use MyGo's signature verification with the
  Ed25519 and ML-DSA-65 public keys embedded in `mygo.json`. Private signing
  keys are kept outside the repository and supplied to release CI as secrets.
- The application makes no claim to sandbox itself from another process
  already running as the same Windows user.

### Threat Model

| Threat | Existing control | Remaining exposure |
| --- | --- | --- |
| Community relay outage or reconnect storm | Cached static data, stale-cache fallback, optional-query degradation, bounded retry/backoff, traffic narrowing. | Live state becomes stale or unavailable; the relay is trusted for the correctness of what it serves. |
| Malformed or changed relay schema/data | Schema-driven decode, cache invalidation on decode errors, parser versions and signatures, safe fallbacks. | Semantically valid but incorrect values can still be displayed or trigger a notification. |
| Malicious localization content | Fixed CDN host, response-size cap, stale fallback, XML escaping for toast text. | Incorrect names can appear; the mirror is trusted for translation content. |
| Wrong game-window association | Unique-match ladder, explicit-key behavior, PID deduplication and recheck, overlay fallback. | Heuristics can still associate an unusual multi-client setup incorrectly; no game identity is cryptographically verified. |
| Same-user modification of config, caches, or preview mapping | Validation/clamping, corrupt-config backup, tolerant cache parsing, read-only use of preview data. | Same-user processes are outside the trust boundary and can alter files, windows, or process behavior. |
| Compromised update channel | Signed MyGo update metadata/artifacts and private keys held outside the repo. | A stolen signing key is out of scope. The installer is not Authenticode-signed, so the first download still relies on the release page and Windows reputation warnings. |

Logs and configuration can contain player names/entity IDs and window-matching
metadata such as a Windows username or Sandboxie name. They are local
operational data, not secrets, and the app has no telemetry upload path.

## Update and Distribution

`mygo.json` is the single source for the application name, identifier, version,
installer hook, i18n source, update repository, and update public keys. It is
embedded into the binary so the UI reports the same version the packager uses.
The identifier also matches the toast AppUserModelID.

Development and release tasks live in `mise.toml`:

| Command | Purpose |
| --- | --- |
| `mise run dev` | MyGo development run with live reload and native-module generation/build. |
| `mise run build` | Production build under `build/windows-amd64/`. |
| `mise run test` | Build the host native module, run Rust library tests, then `go test ./...`. |
| `mise run test:release` | Test the release script's validation helpers. |
| `mise run lint` | `go vet`, Rust format check, and Clippy with warnings denied. |
| `mise run fmt` | Format Go and Rust source, excluding generated `mygo.rs`. |
| `mise run generate` | Regenerate MyGo bindings and locale catalog. |
| `mise run release:tag` | Validate the release, bump `mygo.json`, commit, move `main`, tag, and push. |
| `mise run release` | CI-only build and upload of the draft release, using the signing keys and signed-in `gh`. |
| `mise run docs:install` | Install the docs site dependencies. |
| `mise run docs:sync` | Generate docs site content from `docs/`. |
| `mise run docs:dev` | Run the docs site locally. |
| `mise run docs:build` | Build the docs site. |
| `mise run docs:preview` | Preview the built docs site. |

The release script requires an empty working copy on `main`, a semantic
version, an unused tag, and a matching `CHANGELOG.md` section. It updates
`mygo.json` before committing and pushing `main` and `v<version>`. The release
workflow checks that the tag equals the version, builds with both private
update keys, and uploads the installer, update archive, and manifest to a
draft GitHub release. Publishing the draft is a manual final step.

CI runs on Windows for tests, release-script tests, lint, and a production
build. A separate job verifies the action lockfile and runs the repository's
action-policy checks. The Docs workflow builds the docs site on Ubuntu and
deploys it from `main` to GitHub Pages. The installer is not Authenticode-signed; SmartScreen
can therefore warn on first launch even though installed-build updates are
signed.

## Testing Seams

### Deterministic Tests

- `mise run test` builds the native module for the host, runs the Rust library
  tests, and runs all Go tests.
- Rust unit tests cover BSATN frame encoding and decoding, schema signatures
  and cache behavior, query-set replacement/overlap/error handling, region and
  global query planning, derived-set retention, store/derive transitions,
  passive-craft city/region grouping, sticky and idle behavior, static
  parsing/catalogs/cache compatibility, and translation handling.
- Go tests construct `App`, signals, native DTOs, and config stores directly;
  they do not need a visible overlay. Coverage includes preference-to-fetch
  narrowing, alert re-arming, cooldowns, and idle snooze reminders, deferred
  events, travel/idle/buff transitions, structured history, passive-craft city
  grouping and per-account window lifecycle, detached player-card windows,
  filter semantics, account overrides, config migration and persistence, toast
  XML/launch arguments, shortcut configuration/registration and configured
  card-gesture handling, Steam launch-option planning/VDF editing and uninstall
  cleanup, and the complete window-matching ladder.
- `internal/bitcraft` tests verify native-to-UI time/type conversion and
  catalog-to-`Static` construction independently of a live relay.
- `scripts/release.test.ps1` checks release-script validation without pushing
  a tag.

`bitcraft.Guard` and the callback recovery wrappers are reliability seams,
not substitutes for assertions: a recovered snapshot panic is logged and the
frame is skipped.

### Live Relay Tests

Live tests are opt-in and are not part of normal CI:

```sh
BITCRAFT_LIVE=1 go test ./internal/bitcraft -run TestLiveBackend -v
```

`BITCRAFT_LIVE_USERS` (or the singular `BITCRAFT_LIVE_USER`) selects accounts;
`BITCRAFT_LIVE_CACHE`, `BITCRAFT_LIVE_LOG`, `BITCRAFT_LIVE_FORCE_REGION`,
`BITCRAFT_LIVE_LOCALE`, and `BITCRAFT_LIVE_OBSERVE` control cache reuse,
logging, migration exercise, localization, and observation time. The test
also reads static data, accounts, and snapshots from inside the event callback
to catch reentrancy deadlocks. Account names are supplied by the operator, not
hardcoded in production code.

Rust contains ignored live protocol/hub tests. Traffic measurement is enabled
explicitly:

```sh
cargo test --manifest-path internal/backend/rust/Cargo.toml --target x86_64-pc-windows-msvc --lib live_traffic -- --ignored --nocapture
```

`BITCRAFT_LIVE_USERS`, `BITCRAFT_LIVE_CACHE`,
`BITCRAFT_TRAFFIC_SCENARIOS`, `BITCRAFT_TRAFFIC_WINDOW`, and
`BITCRAFT_TRAFFIC_SETTLE` select accounts, cache, fetch scenarios, and
measurement timing. `traffic.rs` attributes bytes and operations by
connection, logical query set, and table so subscription changes can be
compared rather than guessed.

### UI Automation

Building with `-tags e2e` links MyGo's automation plugin through
`e2e_automation.go`. Setting `MYGO_AUTOMATION` to a socket path enables the
`mygo-automation` CLI for UI operations and screenshots. Release builds do not
include this plugin.

For native-module changes, MyGo can also generate/build/vet the module without
opening the app (`mygo native check`, documented in
`internal/backend/AGENTS.md`). `mise run lint` and `mise run build` are the
final local gates before a release.

## Current Constraints

These are limits of the code at the snapshot commit, not aspirations.

### Upstream and Protocol

- BitCraftSync is community-operated. Availability and correctness of live
  data depend on that service, and there is no alternate relay configuration.
- The client implements only uncompressed SpacetimeDB v2 BSATN and the current
  schema request shape. Game or relay changes to tables, columns, framing, or
  query behavior can degrade parts of the display until the app is updated.
  Schema invalidation handles drift; it cannot invent missing semantics.
- Transaction updates carry no authoritative transaction time, so ETAs and
  idle calculations depend on a best-RTT clock estimate.
- Game translations depend on the Brico mirror plus relay corrections. Missing
  or outdated translations fall back to English, and missing static data falls
  back to IDs.

### Product Behavior

- Windows 10/11 x64 is the shipping target. The overlay requires the game in
  borderless or windowed mode; exclusive fullscreen is unsupported.
- Crafting, gathering, building, terraforming, passive crafts, placeables,
  buffs, and travel have detailed views. Attack, stun, and knocked-out are
  status labels; other player actions are not currently visualized.
- Public craft projects and claim-wide views are unsupported.
- There is no offline live-state cache. Static names survive restart, but
  account values require the relay. Notification history is session-only.
- Buff icons are generic Lucide icons mapped from game icon codes, not the
  original game artwork.
- Buff expiry notifications follow the server's start + duration, but the
  game's buff HUD derives a whole-second remaining time from a client clock
  that is resynced only occasionally, then counts it down with a local tween.
  A notification can therefore appear about 1-2 seconds before the in-game
  icon disappears, or rarely after it.
- Game-window focusing is heuristic and depends on visible windows, process
  access, and optional Sandboxie/preview metadata. Failure falls back to the
  overlay.
- The first launch downloads roughly 11 MB of static game data; until it is
  available, names can appear as IDs.
- One process instance is allowed by design. Multiple independent monitor
  processes are not a supported scaling model.
- Windows Authenticode signing is not configured.

## Where to Look

Links are relative to the repository root.

| Concern | Files |
| --- | --- |
| Entry point, single instance, directories, logging | [main.go](main.go) |
| Process-wide signals, windows, overlay loop, tray | [app.go](app.go) |
| Overlay composition, account cards, and display formatting | [overlay.go](overlay.go), [overlay_rows.go](overlay_rows.go), [controls.go](controls.go), [theme.go](theme.go), [format.go](format.go) |
| Global shortcuts, unlock modifier, and card/window-switch input | [shortcuts.go](shortcuts.go), [modifier_windows.go](modifier_windows.go), [modifier_other.go](modifier_other.go) |
| Passive-craft card preview and per-account list windows | [passive.go](passive.go), [windows.go](windows.go) |
| Detached per-player card windows | [detached.go](detached.go), [windows.go](windows.go) |
| Click-through input regions and window sizing | [inputregion.go](inputregion.go), [resize_knob.go](resize_knob.go) |
| Menus and buff tooltip windows | [menu.go](menu.go), [bufftip.go](bufftip.go), [buffbadge.go](buffbadge.go), [bufficons.go](bufficons.go) |
| Settings views and account overrides | [settings.go](settings.go), [account_settings.go](account_settings.go), [search.go](search.go) |
| Preference application and fetch narrowing | [prefs.go](prefs.go), [config.go](config.go) |
| Notification candidates to user notifications | [notify.go](notify.go), [notify_filter.go](notify_filter.go), [notify_other.go](notify_other.go) |
| Windows toast registration, COM activation, XML | [notify_windows.go](notify_windows.go), [shortcut_windows.go](shortcut_windows.go) |
| Notification history | [history.go](history.go) |
| Spawn, buff, and placeable filters | [spawn_filter.go](spawn_filter.go), [buff_filter.go](buff_filter.go), [placeable_filter.go](placeable_filter.go), [filter_window.go](filter_window.go) |
| Game-window matching, activation, and window switching | [windowfocus.go](windowfocus.go), [windowfocus_windows.go](windowfocus_windows.go), [windowfocus_other.go](windowfocus_other.go) |
| Steam launch command, launch options, and uninstall cleanup | [steam_launch.go](steam_launch.go), [steam_launch_windows.go](steam_launch_windows.go), [steam_launch_other.go](steam_launch_other.go), [steam_launch_test.go](steam_launch_test.go) |
| Embedded resources, app version, licenses | [embed.go](embed.go), [icons.go](icons.go), [licenses.go](licenses.go), [resources](resources/), [licenses](licenses/) |
| Go native facade and UI types | [facade.go](internal/bitcraft/facade.go), [snapshot.go](internal/bitcraft/snapshot.go), [events.go](internal/bitcraft/events.go), [guard.go](internal/bitcraft/guard.go) |
| Go static catalog and classification | [static.go](internal/bitcraft/static.go), [static_localize.go](internal/bitcraft/static_localize.go), [buffs.go](internal/bitcraft/buffs.go), [placeables.go](internal/bitcraft/placeables.go), [spawns.go](internal/bitcraft/spawns.go) |
| Native contract and generated binding | [backend.go](internal/backend/backend.go), [backend_native.go](internal/backend/backend_native.go), [native module notes](internal/backend/AGENTS.md) |
| Rust factory and generated ABI | [lib.rs](internal/backend/rust/src/lib.rs), [mygo.rs](internal/backend/rust/src/mygo.rs) |
| Rust account/region/static/clock hub | [hub.rs](internal/backend/rust/src/hub.rs) |
| Region/global loops and query planning | [region.rs](internal/backend/rust/src/region.rs) |
| Additive subscription state | [query.rs](internal/backend/rust/src/query.rs) |
| v2 protocol and dynamic values | [protocol.rs](internal/backend/rust/src/protocol.rs), [bsatn.rs](internal/backend/rust/src/bsatn.rs), [value.rs](internal/backend/rust/src/value.rs) |
| Schema and relay HTTP | [schema.rs](internal/backend/rust/src/schema.rs), [api.rs](internal/backend/rust/src/api.rs) |
| Live row memory and derived views/events | [store.rs](internal/backend/rust/src/store.rs), [derive.rs](internal/backend/rust/src/derive.rs), [model.rs](internal/backend/rust/src/model.rs) |
| Static game data and translation | [game.rs](internal/backend/rust/src/game.rs), [static_parse.rs](internal/backend/rust/src/static_parse.rs), [translate.rs](internal/backend/rust/src/translate.rs) |
| Traffic accounting | [traffic.rs](internal/backend/rust/src/traffic.rs) |
| Rust package and dependency pins | [Cargo.toml](internal/backend/rust/Cargo.toml), [Cargo.lock](internal/backend/rust/Cargo.lock), [about.toml](internal/backend/rust/about.toml) |
| UI i18n sources and generated catalog | [en.json](locales/en.json), [ja.json](locales/ja.json), [catalog_gen.go](locales/catalog_gen.go) |
| Go live integration and facade tests | [live_test.go](internal/bitcraft/live_test.go), [facade_test.go](internal/bitcraft/facade_test.go) |
| App-level tests | [app_test.go](app_test.go), [config_test.go](config_test.go), [notify_test.go](notify_test.go), [history_test.go](history_test.go), [passive_test.go](passive_test.go), [detached_test.go](detached_test.go), [windowfocus_test.go](windowfocus_test.go) |
| UI automation build seam | [e2e_automation.go](e2e_automation.go) |
| Build, packaging, updates | [mygo.json](mygo.json), [mise.toml](mise.toml), [installer.nsh](installer.nsh) |
| Release scripts and workflows | [release.ps1](scripts/release.ps1), [release-lib.ps1](scripts/release-lib.ps1), [ci.yml](.github/workflows/ci.yml), [release.yml](.github/workflows/release.yml), [docs.yml](.github/workflows/docs.yml) |

## Related Documents

- [README (English)](README.md)
- [README (Japanese)](README.ja.md)
- [Repository development and release notes](AGENTS.md)
- [Native module development notes](internal/backend/AGENTS.md)
- [Changelog](CHANGELOG.md)
- [GitHub repository](https://github.com/hu-ja-ja/BitCraft_Monitor)

Specialized documents:

- [Notification Reference](docs/notifications.mdx) — triggers, thresholds,
  re-arm rules, cooldown, shared filters, deferred events, badges, history.
- [Display and Window Reference](docs/display.mdx) — card sections, status
  priority, passive-craft/history windows, lock and input regions.
- [Settings, Filters, and Persistence](docs/settings.mdx) — defaults, ranges,
  per-account overrides, migrations, fetch narrowing, reset steps.
- [Data, Network, and Local Files](docs/data-and-privacy.mdx) — endpoints,
  request contents, local files, logs, offline behavior, privacy boundaries.
- [State Derivation, Idle Detection, and Event Internals](docs/dev/state-and-events.mdx)
  — store memory, sticky work, account views, exact event rules, snapshot checks.
- [Relay Engine, Subscription Planning, and Traffic](docs/dev/relay-engine.mdx)
  — query planning, additive set state machine, reconnects, region migration,
  server clock, traffic accounting.
- [Static Game Data and Localization](docs/dev/static-data.mdx) — parts, parsing,
  cache, staleness, translation precedence, catalog delivery.
- [Adding a Feature](docs/dev/adding-features.mdx) — cross-layer checklist for
  relay fields, notifications, settings, static data, and windows.
