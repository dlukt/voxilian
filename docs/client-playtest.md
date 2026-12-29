# Desktop client playtest

## Weapon practice

**From swing 75 onward, every eligible hit can earn a skill gain.**
The [fighter guide](client-guide.md#training-a-fighter) explains when the
counter resets. These tests use disposable worlds and test characters.

- [x] **Hit on swing 75.** Start at 74 saved unarmed swings and punch a
  Young Rat. Punch increased from 10% to 11% on the first hit.
- [x] **Miss on swing 75.** In another run the first punch missed.
  The book stayed at **75 / 75** through swing 79. The
  [hit on swing 80](media/live-practice-gain.png) improved Punch.
  The history announced readiness once.
- [x] **Restore a longer streak.** Start at 100 saved swings. The book
  opened at **75 / 75**. Swing 104 earned a gain. In all three runs,
  signing back in restored Punch at 11% and practice at 0 / 75.
- [x] **Check the limits.** On PostgreSQL, exercise the 1–99% curve
  with scripted rolls at 20 and 30 base HP. When the ten-point window
  filled, practice persisted through 75 and 150 swings. The next window
  allowed a gain. A refused attack gave no practice.

![Unarmed practice ready after a missed punch on swing 75](media/live-practice-ready.png)

### Swings to the first unarmed gain

Each row uses 10,000 seeded trials per rule against the Young Rat profile.
Keep the fighter at 20 base HP, 50 Might, 50 Agility, 30 Aim and 15
Intellect. Count eligible swings across targets until the first gain,
with an open training window. These simulations isolate the hit and
training rolls. Travel, downtime, health growth and other gains are
outside the comparison.

| Starting skills | Previous median | New median | New 90th percentile |
|---|---:|---:|---:|
| Punch 10%, Brawling unlearned | 225 | 78 | 88 |
| Punch 10%, Brawling 10% | 225 | 77 | 84 |

Run the boundary, recovery and progression tests from the repository root.

```sh
go -C backend/voxilian test -count=1 -run 'Test(AdvancementSwingChecks|ReadyMiss|WeaponMiss|WeaponPractice|RejectedDamageCannotTrain|TrainingGrindPG|SeededWeaponCurve)' ./internal/sim ./internal/gateway ./internal/persist
```

### Weapon readiness builds

| Archive in `build/` | SHA-256 |
|---|---|
| `Voxilian-linux-x86_64-LAN.zip` | `89b2c231abba6ee7e5799f21183052d6ab2fb4079b8d256afa2a7932ad5d7ec6` |
| `Voxilian-linux-x86_64.zip` | `2d30107e6dd7d15cbcbb799efdbd141b4f1e40074650d18491b119f3769120e3` |
| `Voxilian-windows-x86_64-LAN.zip` | `77fd049317acbce73f72cfdd12ea99a8db6bbd22269294118053eaad9b376039` |
| `Voxilian-client-update.zip` | `e89f5581af99919aa3d4cf96d13f61bb1e34d8dba5a522d604f9ffe9778aedd5` |

- [x] Pass 128 client tests on Linux and under Wine with the Windows
  runtime. Verify 88 terrain vectors and open the Linux LAN build at
  1920 × 1080. Check the book, guide and history in both exported packs.
- [x] Apply the Windows update to seven earlier packages. Compare every
  result with the full package and open the patched game with ANGLE at
  960 × 540 under Wine.

## Earlier fixed-interval playtest

This version checked only every 75th swing. See [weapon practice](#weapon-practice)
for the current rules.

- [x] **Check the first fight.** In both classic and procedural Saltwind,
  hold **E** for two swings and **F** for two more. Release each key and
  wait for another attack interval. The book showed **4 / 75** and the
  server restored that count on sign-in in both worlds.
- [x] **Check the boundary.** At 20 and 30 base HP, test progression from
  1% to 99% with scripted rolls and a PostgreSQL save after each gain.
  Check that 25 saved attempts show as 25 / 75. Changing base HP leaves
  practice alone. A legal miss counts and a rejected attack does not.
- [x] **Check the interface.** Verify the ability book, field guide and
  history in both exported packs. The history reports a check at 75
  even if the skill stays the same. Swing 15 produces no message.

![Unarmed practice at four of 75 swings in the ability book](media/live-weapon-practice.png)

### Weapon practice builds

| Archive in `build/` | SHA-256 |
|---|---|
| `Voxilian-linux-x86_64-LAN.zip` | `7cbd93c901cf2a575dd3764f7b15db18313b4a99760d56551b689352de6d76e3` |
| `Voxilian-linux-x86_64.zip` | `2745e1fa1d1fbcc5cb3960d5e9f4ac78ddcdadcec96d3912e836d3b293061e31` |
| `Voxilian-windows-x86_64-LAN.zip` | `e35c31e2f2203d989f91441abdcc4bdab73d5df92b61819e3f916b65d720cc20` |
| `Voxilian-client-update.zip` | `ebbf19d4d9b0f31b7b60dbc0dcfa95d6726047ebba9d03736e52582b15ee7c2f` |

- [x] Run all 128 client tests on Linux and under Wine with the Windows
  runtime. Check 88 terrain vectors and open the Linux LAN build at 1920 × 1080.
- [x] Apply the Windows update to six earlier packages, compare each
  result with the full package and start the patched game with ANGLE
  at 960 × 540 under Wine.

## Hold to attack

- [x] **Compare holding and tapping.** In the previous Linux package,
  a 2.4 second hold sent one attack. The updated package sent three
  attacks to the same rat. Three separate taps still sent three attacks.
  Repeat with both **E** and **F**.
- [x] **Count swings on the server.** Run the [live check](#reproduce-the-live-check)
  on classic and procedural worlds. Hold **E** for two counted swings,
  release for 1.25 seconds, then repeat with **F**. No extra swings arrived.
  All four counted toward unarmed practice after signing in again.
- [x] **Hold through a kill.** In two separate fights, the server counted
  14 and 6 swings. Keep **E** down for another 2.35 seconds after the
  rat falls. Neither fight produced another attack or a pickup.
- [x] **Check the controls.** Cover range, target changes, key repeats,
  focus loss, chat, menu, death and a remapped mouse button in
  [the input tests](../tests/attack_test.gd). Check the bottom bar
  at 960 × 540 and keep the rat visible under the crosshair.

![Holding E against one Young Rat with the release prompt below the fight](media/live-hold-attack.png)

### Hold to attack builds

| Archive in `build/` | SHA-256 |
|---|---|
| `Voxilian-linux-x86_64-LAN.zip` | `55277aa52c635ebddfe665f8c0373bd884be30077d6aeaef496ed02376f42e2a` |
| `Voxilian-linux-x86_64.zip` | `c4ac396fc7cf76d0aac7a58a278bb1155e6e2495aded5f15b6c4c2a0d04bb2fb` |
| `Voxilian-windows-x86_64-LAN.zip` | `36dfa455cc133143a7c32e9f18c79c34fe27a20f117af7f9ac2f8e29e73b7c1c` |
| `Voxilian-client-update.zip` | `d7ad412602356b4a8aac76afbb1c3e691736584840b9fd1e675cdb443d1d3e3d` |

- [x] Run all 127 tests on Linux and under Wine with the Windows runtime.
  Check all 88 terrain vectors and open the Linux LAN build at 1920 × 1080.
- [x] Apply the Windows update to five earlier packages, compare every
  file against the full build and launch the patched game with ANGLE
  at 960 × 540 under Wine.

## Combat log

- [x] **Separate a punch from the rat's attack.** In 1,024 simulations
  with a 20 HP fighter and 11% Dodge, 758 punches landed. No punch
  reduced the fighter's HP. In 209 trials a landed punch was followed
  by a hit from the rat on the very next server tick. The rat also
  attacked while the fighter stood still.
- [x] **Check the messages against the health bar.** In a live fight
  on a disposable procedural world, the log said “Young Rat was hit”
  at 20/20 HP. One tick later (50 ms) it said “You were hit” at 19/20.
  With no more player attacks, the rat missed six times. The fighter
  recovered to 20/20 before the next hit brought HP back to 19/20.
  Press **Enter** to review the fight.

![Combat history and the health bar showing 19 of 20 HP](media/live-combat-history.png)

Run the timing regression from the repository root.

```sh
go -C backend/voxilian test -count=1 -run '^TestPunchAndMobStrikeHaveIndependentDamageAndTiming$' ./internal/sim
```

### Combat log builds

| Archive in `build/` | SHA-256 |
|---|---|
| `Voxilian-linux-x86_64-LAN.zip` | `3a6ea2acb536d72f577f954f8e3a6c22095a259aa6d5e388d88b5f673ced918c` |
| `Voxilian-linux-x86_64.zip` | `953a8062968004bda70f52ee71753d11cfcde5f9176ee327ebf3f7a86aa28dc5` |
| `Voxilian-windows-x86_64-LAN.zip` | `c2a08a237f4af9581ff6080a3e8776fe4610fd0b76cb74ee34fe733cea0d9150` |
| `Voxilian-client-update.zip` | `f5bbc092b8c36c82b9c2ce79b75df19dba409750fe1070f49db2785eb737083b` |

- [x] Run all 122 client tests on Linux and under Wine with the Windows
  runtime. Verify 88 terrain vectors and launch the Linux LAN build
  in a 1920 × 1080 window. Check both exported packs against the same
  sequence of HP updates, hits and misses.
- [x] Apply the patch to each of four previous Windows packages and
  compare the result with the full package. Launch a patched build
  under Wine with ANGLE at 960 × 540.

## Fighter playtest

This earlier test used a temporary 15-swing interval for beginners.
The [current rule](#weapon-practice) checks each eligible hit from swing 75.

The [fighter guide](client-guide.md#training-a-fighter) explains starting
points, gear and skill checks. This pass used a 20 HP character with
50 Might, 15 Intellect, 50 Stamina, 50 Agility, 5 Mysticism and 30 Aim.
Dodge, Slash and Punch began at 10% each. The fighter put the mace away.

- [x] **Compare the first encounter.** Run 512 fixed seeds for each
  opponent on the same spot near the east gate. Start each fight at
  full health, punch every 1.25 seconds and stop at the first lethal hit.
  The three separate spawns now use the same Young Rat profile.

| Opponent | Lethal to player | Ended at 5 HP or less, including deaths | Median HP left | Median swings |
|---|---:|---:|---:|---:|
| Giant Rat | 127 | 225 | 7 | 16 |
| Young Rat | 0 | 2 | 17 | 11 |

Reproduce the comparison from the repository root with the following command.

```sh
go -C backend/voxilian test -count=1 -v -run 'TestSaltwind(EastRoadRatEncounters|UnarmedFirstFight)' ./internal/content
```

- [x] **Play on both world types.** In classic and procedural Saltwind,
  the [Armsmaster](media/live-trainer.png) reported 20 of the required
  157 tier 1 points for Brawling. One Young Rat approached the gate.
  The first punch advanced the count to 1 of 15. After resting at the
  shrine, changing characters and signing in again, the count was
  intact and the mace was still in the pack.
- [x] **Continue the fight.** In two longer runs on disposable procedural
  worlds, check the [book](media/live-abilities.png) and combat history at
  960 × 540. The first run gained Punch on swing 45 after two checks
  without a gain. In the second, Punch gained on swings 15 and 30.
  [Punch at 12% and Dodge at 11%](media/live-saved-skills.png) survived
  signing back in. The number of swings to a gain varies.
- [x] **Check the threshold.** Test saved attempts, rejected attacks,
  temporary HP, crossing 30 base HP, private delivery and failed writes.
  Exercise both the 15- and 75-swing intervals against PostgreSQL.

![A Young Rat fight with a loot marker, a 15-swing check and a Punch gain](media/live-skill-gain.png)

### Earlier fighter builds

| Archive in `build/` | SHA-256 |
|---|---|
| `Voxilian-windows-x86_64-LAN.zip` | `9812469555fc55b6841c1dde437c053637320d612b6d0b433ab665f858c2a5a2` |
| `Voxilian-client-update.zip` | `08ee2ed9859de5f11f94a1af20fb34ac2b48c4fddd2e2deeb17fd224668e2ea6` |
| `Voxilian-linux-x86_64.zip` | `b19a8f22e97be259c38c8d450e505199e44c15bc90a6bd8d8eccd1a0afdc9c95` |

- [x] Run all 121 tests on Linux and on Godot 4.8 for Windows under Wine.
  Check all 88 generated terrain vectors, archive contents, headless
  startup and a Linux window at 960 × 540.
- [x] Extract the update over each of the three older Windows builds
  and compare every file with the full package. The old mouse-look
  update filename now points to a copy of the same three-file patch.
- [x] Open the patched `Remote desktop.cmd` under Wine, verify the LAN
  address at sign-in and enter Practice island at 960 × 540.
- [x] Use the packaged Windows helper and LAN profile to retrieve the
  public sign-in keys and open a game WebSocket with the Windows Godot
  client under Wine. This connection test ended before login. The NUC
  and its remote desktop connection still need a separate check.

## Performance budget

The reference test machine for this pass is the available Linux x86-64
host (i9-14900K, 32 logical processors, 124 GiB RAM). Use Mesa software
rendering under Xvfb at 1152 × 648, GL Compatibility, sound output disabled
and a loopback connection to the disposable Compose stack. This is a
repeatable CPU rendering test. A minimum discrete GPU remains unmeasured.

Before sampling the two routes, target a 33 ms median frame and 50 ms
95th percentile, process RSS below 768 MiB per game instance, and control
within 3 seconds of choosing Enter. Exclude time in the identity provider.
Report long frames and client corrections over 0.5 m separately from
confirmed portal jumps. Record complete 218 frame bytes, including headers.
The fletcher visit and west gate return should both end on the same socket
they started on. Check persistence on a new socket afterward.

## Results · 27 December 2026

Runs used the client in this worktree against server revision `781220f`,
Godot 4.8 stable `6b1d9928d`, Mesa 26.3.3 llvmpipe and a 20 Hz world.
Each mode used its own PostgreSQL 18 database and Keycloak realm. The
procedural seed was 18446744073709551615. The live accounts below were
temporary and had no operator access.

| Route | Mode | Frames | Median | p95 | Longest | Peak RSS | Entry | 218 bytes | Corrections |
|---|---|---:|---:|---:|---:|---:|---:|---:|---:|
| Fletcher | Classic | 370 | 17.20 ms | 21.09 ms | 63.49 ms | 475.1 MiB | 1,299 ms | 34,617 | 1 |
| Fletcher | Procedural | 256 | 24.55 ms | 31.60 ms | 75.15 ms | 474.4 MiB | 174 ms | 0 | 0 |
| Gate return | Classic | 1,407 | 11.54 ms | 19.73 ms | 128.49 ms | 474.9 MiB | 1,242 ms | 132,770 | 3 |
| Gate return | Procedural | 985 | 17.73 ms | 24.98 ms | 92.65 ms | 473.2 MiB | 125 ms | 0 | 2 |

All four runs met the stated budgets. Each route had individual
frames above 60 ms. The longest frame was 128.49 ms on the classic
gate return. Frame times are elapsed intervals during gameplay with
VSync off and a 120 FPS cap. Entry runs from pressing Enter on the
character card through world readiness and the first private inventory.
The fletcher process also hosted a second client with rendering disabled
for that viewport. RSS is the process high-water mark reported by Linux
at the end of each route. It includes both clients during the fletcher
visit and excludes the browser, server and database. Terrain bytes
count only complete 218 messages on
the primary client through the end of the route, before relogging.
These results cover loopback under software rendering. They do not predict
internet latency or performance on a player's GPU.

![A live player facing the Armsmaster and the gate to the Western Vaults](media/western-vaults.webp)

## Reproduce the live check

Use Linux with Docker Compose, Godot 4.8, Go 1.27 and Python 3. The
[driver](../tests/live/run.py) starts a separate Compose project for each
mode on temporary loopback ports. It imports two random-password accounts,
uses isolated Chromium sessions for the real browser flow and calls
[the game](../tests/live/journey.gd) through its normal controls. It tears
down those projects and their volumes at the end. No local user or existing
realm is needed.

```sh
python3 -m venv /tmp/voxilian-check
/tmp/voxilian-check/bin/python -m pip install playwright
# Skip this line when chromium is already on PATH.
/tmp/voxilian-check/bin/python -m playwright install chromium
/tmp/voxilian-check/bin/python tests/live/run.py
```

Use `--mode classic` or `--mode procedural` for one run. To include frame
times with a virtual display, run the following. Expect **Journey complete**
for each mode. The driver reports each route separately, switching to
a fresh character before the gate trip.

```sh
LIBGL_ALWAYS_SOFTWARE=1 xvfb-run -a -s '-screen 0 1280x800x24' \
  /tmp/voxilian-check/bin/python tests/live/run.py --render
```

- [x] **C4** Cross X = 0 in both directions. Exchange one line in each
  direction with a second account. Holding a movement key in chat leaves
  the player stationary. Buy a single fletcher lot and sign back in.
  The buyer retained the equipped mace, 20 arrows and 300 coins. The
  observer kept 500 coins and saw a single buyer on re-entry.
- [x] **C5** From Saltwind, run west to X = −224 and return east to
  X = −80. Both modes used one connection, one ready message and handle 1.
  The vault landing held 35 cells and 140 chunks. The town settled at 49
  cells and 196 chunks with the mesh queue empty.
- [x] **Original east road check** Repeated the live journey on disposable
  classic and procedural worlds after splitting the giant rats into three encounters.
  At X = 35, [a single rat](media/live-rat.png) came within 16 m.
  Ran back through the east gate, selected [Shrine on the map](media/live-map.png),
  walked under the copper roof, pressed **V** and confirmed the
  [resting status](media/live-resting.png) from the server. Chose
  **Stand** in the pack and confirmed the server cleared the flag.
  Compared all 2,304 terrain chunks with the previous layout for each
  of the five seeds in the procedural route test. All matched.

## Additional checks

These were separate exercises of the client. The repeatable driver above
covers the two central routes.

- [x] **Authentication** verified system-browser login, signed identity,
  keyring rotation, restore, revocation and memory-only use. A live 201
  renewal kept the session playable at 398 seconds. With renewal withheld,
  the client cleared its world after the 300-second access lifetime and
  90-second grace period. A fresh login succeeded. An account takeover
  retired the old session without an automatic retry.
- [x] **Streaming** tested four more remaps in each mode. The classic
  landing used to show sky while waiting for terrain. Its local preview
  now yields to server data and never counts toward readiness. All 196
  preview chunks matched the replay. A separate geometry check expanded
  2,304 generated meshes to verify every exposed block face and seam.
- [x] **Hunt and recovery** checked safety, rest, food, equipment, moving
  and unpacking a bag, town attack denial and interruption of Blink. A
  four-player hunt left a corpse and separate loot. A picked-up mushroom
  persisted across login. Competing pickups yielded one recipient. A
  beginner-area death returned home at 1 HP. A second character woke in
  the Underworld, reconnected before acknowledgment and walked north to
  Saltwind.
- [x] **Characters and services** checked both slots, case-insensitive
  duplicate rejection, all 45 starting points, cancellation and confirmed
  deletion of the second slot. Verified a 90-coin bank round trip, an
  empty vault and a 60-coin storage fee. Retrieval replaced the item
  handle. A learned Slash and the 440-coin balance survived login.
- [x] **Exchange** checked group rejection without public fallback, yell,
  emote, gift denial and opt-in. A counteroffer cleared both approvals.
  A completed trade persisted. Cancelling and disconnecting near commit
  left one owner per item. A disconnect after buying left exactly one lot.
- [x] **Display** inspected 640 × 920, 800 × 450, 1152 × 648 and
  2304 × 1296 windows under Xvfb. Verified saved bindings, reduced
  motion, equipped weapon visibility, readable errors, a full-length
  chat line and scrollback. Rechecked a full book of spells at 800 × 450
  after fixing the footer position when pinning a spell.
  The virtual display does not test physical monitor scaling or speakers.
- [x] **Audio** captured the master bus with Godot's dummy audio driver.
  At the default volume, footsteps, menu and pack sounds and all eight
  combat cues produced nonzero output without clipping when played
  individually.

## Linux package

The earlier Linux build with rest controls and the shrine marker had SHA-256
`1cf018771ecec3837fccca0ab3058770a6854fe4120e9d11478980a91e325c79`.
Checked the archive, headless startup and a 960 × 540 window under Xvfb.

The original Linux build used for the longer checks below had SHA-256
`83ff6ef3ba29ab966e5fba530e9a8d00e20bdd008d027e5aebf11a223ecaebb1`.

- [x] Extracted the game outside the repository into a path with spaces.
  Used a fresh profile and launched the executable with only a test
  `xdg-open` on its search path. The launcher completed the real sign-in
  flow with isolated Chromium. All game inputs came from the keyboard
  and mouse through Xvfb.
- [x] Ran a 300-frame headless boot with networking disabled in Debian 13.
  In a separate Debian 13 container, extracted the ZIP as an ordinary
  user with no Go toolchain or editor. Under Xvfb and Mesa 25.0.7,
  checked the title, collision in Practice, the replay, the pack and
  normal exit.
- [x] Interrupted and restarted the replay. Switched focus while moving.
  Cut the socket after about 14 KB during entry and again in play.
  Signed back in after each cut, opened the pack and signed out.
- [x] Enabled **Remember me** with an isolated GNOME Keyring. Closed
  the game, relaunched and used the saved login without opening the
  browser. Entered Saltwind, signed out and verified that **Use saved
  login** reported no saved login.
- [x] Kept a separate game connected in Saltwind for over 400 seconds,
  beyond the 300-second access lifetime and 90-second grace period.
  Verified a chat reply on the same connection, signed out and exited.
- [x] Repeated the fletcher visit with two separately extracted games on
  the procedural world. Created two characters, exchanged greetings and
  used **Nearby** to shop. Checked the saved purchase and a single
  returning traveler. Inspected the mace, pinned Blink and traded the
  arrows for the other player's 500 coins. Changing terms cleared the
  previous approval. Both inventories matched after new browser logins.
- [x] Repeated sign-ins exposed exited Linux helper processes lingering
  until the game closed. After fixing cleanup, repeated the two socket
  cuts. The game had one running companion in play, no remaining child
  processes after sign-out and no defunct processes at either check.

## Windows 10 x86-64 LAN package

The original Windows LAN build had SHA-256
`3dde256e749146cc5cfb5936ce9b7e55ce730dfbc985959c54df15f18de6ccb9`.
The builds are unsigned. See [the LAN setup](../README.md#play-on-a-second-computer)
to build a ZIP for another host.

- [x] Ran all 103 client tests with Godot 4.8 for Windows under Wine
  11.23. Booted the release from a folder with spaces and ran the
  standard OpenGL and low graphics Direct3D 11 paths under Xvfb.
- [x] Connected to the LAN gateway on TCP port 27590. Browser login,
  character creation, entering Saltwind, movement, inventory, chat,
  sign-out and a new login to the same character worked. Used the
  packaged `Low graphics.cmd` to reconnect at 960 × 540.
- [x] Tested saved login, refresh, revocation and clearing credentials
  with the Windows helper in a private Wine profile. The sign-in
  flow used isolated Chromium on the same host as the game.
- [x] Verified the gateway certificate from a separate container.
  The login keys were reachable. The admin console and server
  metrics returned 404.

### Remote mouse look

The Windows 10 NUC test over RDP ran smoothly but the pointer disappeared
without moving the camera. The first patch added right-drag and arrow
keys. The player reported that locked mode still failed over RDP.
The remote launcher now reads positions with the cursor confined and
hidden in free look. The standard launcher retains native mouse capture.

| Before the fighter update | SHA-256 |
|---|---|
| `Voxilian-windows-x86_64-LAN.zip` | `3428e1d9814ecb27aba3c074639f010711baf253eff4fc01edaf0fdf7ea48f6c` |
| `Voxilian-mouse-look-update.zip` | `a2c7fca7d993afa1cd81e2dc1b189b341b9b2582189ccd347eacec09afd34e58` |

- [x] Applied the update to both previous Windows LAN builds. Compared
  every file with the updated full archive. The
  executable, sign-in helper and LAN profile were unchanged.
- [x] Ran 111 client tests on Linux and Windows under Wine, including
  pointer motion with zero relative movement, focus loss, menu input,
  saved controls and the shortcut bar in both modes.
- [x] Launched `Remote desktop.cmd` from the patched folder under Wine
  at 960 × 540. Right-drag changed the view on Practice island and in
  Saltwind replay. Moving the pointer after release left the view
  unchanged. Tested arrow keys, F2, the Controls page and the displayed
  LAN address. Also launched the full build with `Voxilian.exe`.
- [x] Pressed **F2** and turned with no buttons held. Checked that the
  pointer stayed hidden, the camera kept turning at the edge, moving
  inward stopped it, and closing Controls did not resume an old turn.
  Checked the rest hint, shrine marker and map at 800 × 450, 960 × 540
  and 1280 × 720.
- [ ] Confirm locked free look and right-drag on the Windows 10 NUC
  using the same RDP connection that lost mouse movement.

Wine reported a display white-level warning under Xvfb. These checks
do not measure the NUC's graphics, audio or network path.

## Independent release check

- [ ] Give a first-time player a desktop ZIP and a disposable account on
  a clean machine. Ask them to complete the [fletcher route](client-roadmap.md#the-first-online-playtest)
  with the included guide. Let them choose how to reach the shop.
- [ ] Check sound cues, real monitor scaling, control remapping, focus
  changes, a session longer than 390 seconds, a network interruption,
  fresh sign-in and sign-out. Record hardware, driver, resolution,
  archive checksum, steps, sanitized errors and any difficulty. Recheck
  the same route after fixing an issue.

The current wire format supplies handles and presentation flags for other
players. It does not include their character names or creation portraits.
The client uses temporary coat colors and labels such as **Blue traveler**
to distinguish nearby people. If the server closes the socket during
account takeover, the game can show a general connection-loss message
before the more specific reason arrives.
