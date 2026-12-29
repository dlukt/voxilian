# Voxilian client roadmap

**The Godot 4.8 desktop client is playable through C8.** All planned game
features are in place. The remaining release check is a first-time player
trying the packaged build independently on a different machine. See the
[measured results](client-playtest.md) and [implementation checklist](client-implementation-plan.md).

Open [project.godot](../project.godot) in Godot 4.8 and press **F5**, or
start the [Windows or Linux package](client-guide.md). Both offline demos work
immediately. For online play use the [local setup](../README.md#run-a-local-world)
or a hosted world with a test account.

| Shortcut | What happens |
|---|---|
| **1** | Walk into the planks on Practice island and strafe to pass them. |
| **2** | Replay an arrival in Saltwind. Use X to interrupt or R to restart. |
| **3** | Open browser sign-in, choose a character and enter the live world. |
| **W A S D**, **Shift**, mouse | Walk, run and look around. |
| **F2**, arrow keys | Switch to right-drag for remote sessions, or look around with the keyboard. |
| **V**, **M → Shrine** | Rest or stand, and track the shrine for faster vigor recovery. |
| **Tab**, **B**, **M** | Open the pack, ability book or map and field guide. |
| **E**, **N**, **Enter** | Interact, list nearby people or open chat. |
| **Esc**, **F1** | Close a panel, release the pointer or open settings. |

See the [player guide](client-guide.md) for combat, targeting, trading and
account controls. The [replay](../testdata/replay/README.md) uses classic
terrain and scripted packets. After it ends you can keep exploring the
loaded area locally. Nothing is sent or saved.

![Saltwind replay with a passing visitor and the open pack](media/saltwind-replay.webp)

## What we can play at each milestone

Each checkbox links to the [implementation tasks](client-implementation-plan.md).
Check it once those tasks are complete and someone can repeat the demo.

- [x] **[C1 · Walk on one chunk](client-implementation-plan.md#c1-walk-on-one-chunk)**.
  Look around, walk up to the two planks in the shared test chunk, stop at
  the obstacle and walk around it. Escape releases the mouse.
- [x] **[C2 · Replay an arrival](client-implementation-plan.md#c2-replay-an-arrival)**.
  Play a scripted arrival without a network connection. Watch a second actor
  appear, move and disappear. Interrupt loading and start again cleanly.
- [x] **[C3 · Enter Saltwind](client-implementation-plan.md#c3-enter-saltwind)**.
  Sign in through the browser, create or select a character and see the live
  town, your health and your starter items. Leave and re-enter.
- [x] **[C4 · Meet at the fletcher](client-implementation-plan.md#c4-meet-at-the-fletcher)**.
  Pass the two-player test below. This is the first point to review controls,
  responsiveness and missing server information before expanding the game.
- [x] **[C5 · Cross the western gate](client-implementation-plan.md#c5-cross-the-western-gate)**.
  Walk to the Western Vaults and back in both classic and procedural worlds.
  Keep control through the crossing without a loading screen or a new login.
- [x] **[C6 · Survive a hunt](client-implementation-plan.md#c6-survive-a-hunt)**.
  Equip a weapon, fight outside town, cast a spell, collect a drop and
  recover from death. Find the way home from the Underworld.
- [x] **[C7 · Trade and train](client-implementation-plan.md#c7-trade-and-train)**.
  Build a second character, learn an ability, change a trade offer, accept
  the revised terms and retrieve a stored item after logging back in.
- [ ] **[C8 · Hand someone a build](client-implementation-plan.md#c8-hand-someone-a-build)**.
  A first-time tester installs a desktop build, completes the Saltwind test
  without the editor or coaching and reports a problem without exposing secrets.

## The first online playtest

Use the [local development stack](../backend/voxilian/README.md#local-development)
and two different test accounts. Entering twice on the same account takes
over the first session. Use a fresh character for the buyer.

1. Both players spawn in Saltwind. Walk across the plaza and back. Each
   sees the other once. Stop, open chat and exchange a line without moving.
2. Use **M** to track the fletcher near `(2, 0, -2)`. Aim at the fletcher and press **E**, or use **N**. Buy one lot.
   The [current catalog](../backend/voxilian/seed/vendors.yaml) prices 20
   arrows at 200 coins. Expect the buyer's 500 coins to become 300 and the
   mace to stay equipped. The other player's inventory stays unchanged.
3. Disconnect the buyer and sign back in. Verify the same 20 arrows and
   300 coins, a single avatar on the other screen and working controls.
   Record any failure with the client and server revisions and steps.

## Choices for the first build

- **Linux and Windows x86-64** use the root Godot 4.8 project, typed GDScript,
  GL Compatibility, first-person mouse look and keyboard movement. A small
  Go companion handles browser sign-in and optional system keyring access.
  The [LAN playtest](../README.md#play-on-a-second-computer) uses a single
  port for remote sign-in and play.
- **The server decides outcomes.** The client predicts movement and reconciles
  it against the server. Inventory, trading, attacks and spells take effect
  only when the server confirms the change.
- **Both classic and procedural worlds** use the same presentation and
  controls. Web, mobile, operator tools and new game systems are outside
  this desktop roadmap. Client playtests and [backend launch checks](implementation-plan.md)
  provide separate evidence.
