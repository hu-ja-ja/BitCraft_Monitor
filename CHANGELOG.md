# Changelog

## 1.1.1

### Improved

- Reduced unnecessary backend work to lower memory use and improve responsiveness.

### Fixed

- Fixed Steam continuing to count playtime after BitCraft closed while the
  Monitor window opened by Steam auto-launch stayed open.

## 1.1.0

### Added

- Add a Shortcuts tab to the settings screen.
- Add global shortcuts, enabled by default: toggle the overlay (`Ctrl+Alt+O`),
  open settings (`Ctrl+Alt+S`) or notification history (`Ctrl+Alt+H`), toggle
  the lock (`Ctrl+Alt+L`), and switch BitCraft windows in account order
  (`Mouse5` while BitCraft is in the foreground). All can be changed or cleared
  in the Shortcuts tab.
- Add per-player shortcuts to focus each player's game window; the first nine
  accounts default to `Ctrl+Alt+1` through `Ctrl+Alt+9`.
- Hold the temporary unlock key (default `Ctrl`) to temporarily operate the
  overlay, notification history, passive list and detached cards while locked,
  without changing the saved lock state. The key can be changed or disabled in
  the Shortcuts tab.
- While holding the temporary unlock key, click a card to focus its game
  window, or middle-click to move the card between the overlay and its own
  window.
- Highlight the card of the player whose game window is focused. This is on by
  default and can be turned off in Settings > Display.
- Add focus game window and open passive list actions to the player card menu.
- Optionally start Monitor together with BitCraft when BitCraft is launched
  from Steam (experimental; enable in Settings > Info).

### Improved

- Reduced unnecessary UI updates and calculations to improve responsiveness and
  lower resource usage.

### Fixed

- Fixed the placeable and spawn notification filters not refreshing their rows
  when toggled.

## 1.0.0

### Added

- Add optional alerts for placeable completions and state changes.
- Add optional repeat reminders for idle alerts. They repeat every 30 seconds,
  up to 10 times while the same idle period continues.
- Allow users to set a minimum travel distance for completion alerts.
- Passive crafting jobs are now grouped by city, with a separate full-list
  window available for each account.
- Each player's card can be opened in its own headerless window. An option
  keeps the window's bottom edge fixed so the card grows upward.
- Add a reset control for saved per-account settings.

### Improved

- Moved relay connections and subscription management into a Rust native
  module, improving reliability and reducing unnecessary data requests.
- Idle time normally starts from the last recognized activity. Natural stamina
  and HP recovery now count as activity only while the matching buffs are active.
  Idle detection is suppressed while stunned; for knocked-out players, idle
  time is measured from the end of the stun.
- Travel detection now recognizes continuous movement, including while
  mounted, but ignores one-off position jumps such as mounting or teleporting.
- Reorganized the settings screen and clarified the per-account settings
  controls.

## 0.4.0

- Show satiation and notify when it runs low.
- Add buff expiry notifications with a shared buff filter showing buff effects
  and sources.
- Add spawn notifications with a shared spawn filter.
- Add idle notifications.

Buff expiry, idle and spawn notifications are off by default.

- Add a notification history window; each account can be hidden from it.
- Improve desktop notifications with native Windows toasts.
- Keep showing the current action until the character moves.
- Show attacking as a status like walking and idle.
- Refine the overlay layout and status row.
- Allow accounts to be reordered and confirm before removal.
- Notify when expiring placeables disappear.
- Improve game name translations with relay corrections.

**Note: if you updated automatically from 0.3.0, run the new installer once so
  that uninstalling also removes the notification registration.**

## 0.3.0

- Add HP decrease notifications.
- Improve stamina refill notifications.
- Show notification history on player cards.
- Allow notification and display settings to be customized per account.
- Toggle current action, passive crafts and placeables in the overlay.
- Reorganize notification and display settings into clearer sections.
- Stop subscribing to relay data that is no longer needed by the enabled
  display options.

## 0.2.0

- Show progress and completion notifications for construction and terraforming.
- Keep tracking passive crafts and growing placeables in regions the player has
  left.
- Show long buff durations in days and hours.
- Improve relay connection stability with timed-out subscriptions and jittered
  reconnect backoff.
- Refine overlay backgrounds, sizing and lock icons.

## 0.1.0

- First public release.
- Overlay for multiple BitCraft accounts with health, stamina, buffs, crafts,
  gathering, placeables, travel and relay ping.
- Desktop notifications with optional focus of the matching BitCraft window,
  including passive crafts and finishing placeables.
- English and Japanese UI, official game name translations, tray and display
  settings.
- Time displays use the game server clock.
- Signed auto-updates from GitHub releases.
