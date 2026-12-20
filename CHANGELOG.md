# Changelog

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
