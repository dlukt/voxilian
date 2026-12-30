# Voxilian

Explore a voxel world in first person, meet other players in Saltwind,
learn spells, trade and venture through the western gate.

![Voxilian title screen overlooking Saltwind](docs/media/voxilian.webp)

## Play

**From source** open [project.godot](project.godot) in Godot 4.8 and press
**F5**, or run `godot --path .` here. The repository root is the project.
If you keep a separate reference checkout under the project root, an
empty `.gdignore` in that checkout keeps the editor from importing its
assets. The client runs without any reference checkout.

**From a desktop build** extract the complete ZIP. On 64-bit Windows 10
or 11 run `Voxilian.exe`. Try `Low graphics.cmd` for a 960 × 540 window
at 30 FPS on older hardware. Over Remote Desktop or AnyDesk use
`Remote desktop.cmd`. Right-drag to look around or press **F2** to lock
the pointer. In remote free look, move to an edge to keep turning.
On Linux x86-64 run `./Voxilian.x86_64`.
Keep the game, pack, sign-in helper and any included LAN profile together.
See the [player guide](docs/client-guide.md) for all controls.

| Start | What you can do |
|---|---|
| **1** Practice island | Learn movement and collision offline. |
| **2** Saltwind replay | Explore a recorded arrival, test interruption and inspect the pack. |
| **3** Play online | Sign in, create a character and play in the persistent world. |
| **F1** Settings | Change controls, volume, sensitivity, interface size and reduced motion. |
| **F2** Mouse look | Switch between free look and right-drag while playing. Arrow keys turn in either mode. |
| **E** or **F** on a creature | Tap for one swing or hold to keep attacking that creature. Release to stop. |
| **B** Abilities | See [which skills you are training](docs/client-guide.md#training-a-fighter) and your swing count. Press **Enter** to review checks and gains. |
| **V** Rest or stand | Recover vigor up to the displayed limit. Use **M → Shrine** for faster recovery. |

The offline modes run without accounts. Live play requires a running
world and a default browser (`xdg-open` on Linux). The editor builds the
sign-in helper with Go 1.27 on first use. Both ZIPs include the helper.

## Build a world

On Linux with Unreal Engine 5.9 and Go 1.27, run
`bash tools/world_editor.sh` to open the [World Builder](docs/world-editor.md).
Start with the [Saltwind draft](worldbuilding/saltwind.json), sketch on
the plan and use **Walk in Godot** to explore the result offline. For a
walkthrough without Unreal, run `bash tools/world_editor.sh play`.
To [walk the checked North Gate map in Unreal](docs/north-gate.md#play-in-unreal),
run `bash tools/world_editor.sh game`. Use `bash tools/world_editor.sh package`
to [build a standalone Linux walkthrough](docs/north-gate.md#standalone-linux-walkthrough).
Compare the [blockout and finished waystation](docs/north-gate-review.md)
at the same four stops, with frame times for Epic and Low.
Drafts, Unreal art and the published server world stay separate.
Use `bash tools/world_editor.sh online` to
[sign in and enter Saltwind](docs/unreal-online.md) on a development server.
Meet a Godot player [at the fletcher](docs/unreal-market.md), then
[cross the west gate together](docs/unreal-west-gate.md).

## Play on a second computer

If the ZIP includes `lan.json`, press **3**, check the displayed server
and choose **Open browser**. Sign in with the separate playtest account.
The browser must run on the same machine as the client.

To host a separate test world from a Linux development machine, use
Docker Compose 2.24.4 or newer, OpenSSL, Python 3 and the build tools
below. Substitute the host's private IPv4 address.

```sh
python3 tools/lan/world.py up 192.168.10.9
bash tools/build_client.sh --windows --lan "$HOME/.local/share/voxilian-lan/27590/lan.json"
```

Copy `build/Voxilian-windows-x86_64-LAN.zip` to the other computer.
The host keeps the login in `~/.local/share/voxilian-lan/27590/player.txt`.
Share it privately. Keep the rest of the state directory on the host.
The ZIP carries the server address and public certificate. The helper
uses local port 8180. It connects to both services on the host over
TLS on TCP port 27590.

### Continue a LAN playtest on the Linux host

Keep the LAN world running. The Linux client can use the same account
and characters as the Windows client. To build it for the first time
or refresh it after client changes, run this from the repository root.

```sh
bash tools/build_client.sh --lan "$HOME/.local/share/voxilian-lan/27590/lan.json"
```

Launch `./build/linux-lan/Voxilian.x86_64`, press **3** and check the
address. Choose **Open browser** and sign in with the playtest account.
The helper needs port 8180 free. The separate development world below
uses that port and has its own character database.

Use `python3 tools/lan/world.py ps` to check the world and
`python3 tools/lan/world.py stop` to stop it. Repeat the same `up`
command to restart. The game database and realm persist. Use `--port`
on each command to pick a different port and state directory. This is
a private network playtest. Keep the port off the public internet.

## Run a local world

Follow the [development setup](backend/voxilian/README.md#local-development).
Before starting the dev profile for the first time, set the two Keycloak
bootstrap variables described there. The imported realm starts empty.

```sh
cd backend/voxilian
docker compose --profile dev up --build --wait --wait-timeout 240
curl -fsS http://127.0.0.1:8080/readyz
```

In the [local console](http://127.0.0.1:8180/admin/), create an ordinary
user in the **voxilian** realm, set their password and assign
`offline_access` as described in the [realm guide](backend/voxilian/deploy/keycloak/README.md).
Create a second account for the [two-player route](docs/client-roadmap.md#the-first-online-playtest).
Leave the defaults unchanged to connect from the same machine. For another
server see [connection settings](docs/client-guide.md#connection-help).

## Develop and verify

- [Unreal roadmap](docs/unreal-roadmap.md) and [implementation checklist](docs/unreal-implementation-plan.md)
- [Godot roadmap](docs/client-roadmap.md) and [implementation checklist](docs/client-implementation-plan.md)
- [Measured Godot routes and remaining playtest](docs/client-playtest.md)
- [Server reference](docs/backend-spec.md) and [server checklist](docs/implementation-plan.md)

Run these from the root with Godot 4.8, Go 1.27, Python 3 and PyYAML.

```sh
bash .github/scripts/client_test.sh
go -C auth/helper test -race ./...
python3 tools/client_catalog.py --check
bash tools/build_client.sh --pack-only
```

On Linux install the matching **4.8 stable** export templates for the
target system, GNU coreutils and `zip`. Use `bash tools/build_client.sh`
for Linux or add `--windows` for a 64-bit Windows ZIP. Both commands
stage only game resources, verify the pack and boot it headlessly. The
Linux build also runs the exported binary. The Windows build is unsigned.
