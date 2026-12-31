# Rain on the forest road

In the [North Gate game](north-gate.md#play-in-unreal), press **P** to
start a shower. Watch the narrow tracks on the left of the paving.
The dirt darkens before water collects there. Press **P** again and
walk under the eave. The drops stop first. Look back at the track as
the pools shrink and the stone dries.

[![Lanterns along the wet forest road](media/north-gate/weather-lamps.webp)](media/north-gate/weather-lamps.webp)

## Repeat a shower

The [time and cloud controls](north-gate-time.md#change-the-light) still
work independently. **T** advances the time, **L** changes the cloud
layer and **R** returns to the gate with the weather intact. **Tab**
releases the pointer and suspends the controls. Click to resume.

| `-NorthGateWeather=` | Starting conditions |
| --- | --- |
| `AfterRain` | Damp reference with no falling drops. Default. |
| `Dry` | Empty ruts, dry stone, light breeze |
| `Rain` | Full shower, steady gusts, filled ruts |
| `Cycle` | Repeat the 28-second sequence below |

Use a fresh output directory and keep the same graphics settings for
each comparison. From the [Linux package](north-gate.md#capture-the-route)
run the following command.

```sh
out=$(mktemp -d "$PWD/../shower.XXXXXXXX")
./Voxilian.sh -UserDir="$out" -NorthGateRun=Tour -NorthGateWeather=Cycle \
  -NorthGateTime=Afternoon -NorthGateSky=Overcast -NorthGateFog=1 -NorthGateEV=0 \
  -windowed -ForceRes -ResX=1920 -ResY=1080 -NoVSync -benchmark -fps=30 \
  -ExecCmds="r.ScreenPercentage 100,r.DynamicRes.OperationMode 0,t.MaxFPS 60"
```

* Add `-DumpMovie` to save the individual frames under
  `Saved/Screenshots/Linux`. Allow several GiB for the PNGs. The fixed
  clock advances 30 frames per simulated second even on slow storage.
  Use the [standalone procedure](unreal-budgets.md#standalone-acceptance)
  for timings.
* Use `-NorthGateTime=Night -NorthGateForest` to follow the road past
  the second bench to the fork. Use `-NorthGateRun=Capture` with
  `Dry`, `Rain` or `AfterRain` to compare matching stills. Both routes
  hold each view for 60 frames. The automated walk ignores manual changes.
* Omit `-NorthGateRun`, `-benchmark` and `-fps=30` to watch from the gate or
  walk by hand at normal speed. Pressing **P** during the cycle switches
  to manual control from the current amount of water.
* For a fixed view, remove `-NorthGateRun=Tour`, set the time to Night
  and add `-DumpMovie -BenchmarkSeconds=56.25`. Append `,ShowHUD` inside
  the `-ExecCmds` quotes to hide the controls. Keep the second cycle,
  frames 840–1679. This gives lighting and streaming a full cycle to settle
  before comparing the two dry frames.

| Seconds | What to look for |
| --- | --- |
| 0–2 | Dry road, stems anchored to the ground |
| 2–5 | Drops and wind build up. Damp patches spread from 2.35 s. |
| 4–9 | Pools fill low spots. The thin film reaches full strength at 7 s. |
| 9–12 | Ripples in the exposed ruts and a dry seat inside |
| 12–14.5 | Gusts ease and the shower stops. Pools start receding at 14 s. |
| 14.5–28 | The film dries by 25 s. The last pool drains by 27 s. |

## One night shower

The same camera stays at A for this 28-second sequence. Look at the
ruts below the far lamp and the nearest strip of cobbles. The ground
still reflects light just after the shower stops.

| 1.5 s · Dry | 10.5 s · Rain |
| --- | --- |
| [![Wheel marks before the shower](media/north-gate/weather-before.webp)](media/north-gate/weather-before.webp) | [![Water gathers in both ruts](media/north-gate/weather-full.webp)](media/north-gate/weather-full.webp) |
| **16 s · Draining** | **27.5 s · Dry again** |
| [![Wet tracks after the last drops](media/north-gate/weather-draining.webp)](media/north-gate/weather-draining.webp) | [![Empty tracks with the same moonlight](media/north-gate/weather-after.webp)](media/north-gate/weather-after.webp) |

The four frames above are 885, 1155, 1320 and 1665 on Epic. On the cobble
strip from (1050,802) to (1360,970), mean [screen luma](#what-changed-in-play)
fell from 97.3 to 83.5, then rose through 84.7 to 97.2. The largest
change between consecutive frames in this patch was 0.48 on the
0–255 scale. I also checked the complete cycle in motion, the approach
and return in both graphics profiles and the longer walk at night.

## Look across the threshold

| A · Dry afternoon | A · Same sky, full shower |
| --- | --- |
| ![Dry track at the gate](media/north-gate/weather-dry.webp) | ![Water in the wheel tracks](media/north-gate/weather-rain.webp) |

| C · Looking out through the window | D · Back toward the road |
| --- | --- |
| ![Dry seat and stone sill](media/north-gate/weather-seat.webp) | ![The wet road beyond the timber deck](media/north-gate/weather-door.webp) |

| Low · Inside the forest rest | Low · Facing its bench |
| --- | --- |
| ![View along the clear aisle](media/north-gate/weather-aisle.webp) | ![Dry oak against the wet forest](media/north-gate/weather-bench.webp) |

## How cover and motion work

The [weather clock](../unreal/Source/Voxilian/Private/NorthGateRain.cpp)
drives the [play instance](../unreal/Source/Voxilian/Private/NorthGateWeather.cpp).
The map retains its saved materials. In play, the ground, paving, trees
and shower share the clock, drop rate, film and standing water. Each
kit surface uses its own absorption. The oak floor and seat stay dry.

* A point-sampled map holds the height of the highest solid in each
  one-metre column of the checked world snapshot. Leaves attenuate
  rain. The gate arch, market canvas and both shelters stop it. The
  map moves with the [fitted rest](roadside-import.md). Its edges follow
  the gameplay boxes, so a curved trim or a gap between individual
  slates has no effect on coverage.
* A single batch of 10,400 streaks falls through a 44 × 44 × 14 m volume.
  Horizontal wraps happen outside the visible radius. Each drop has
  an independent starting height and speed. Deriving speed from height
  made every drop reach the same one-metre layer five seconds in.
  A regression test now checks all 14 layers at that instant. The shader tests
  both cover height and scene depth. Drawing after motion blur would
  show drops above the roof through the beam. The shower now draws
  after depth of field with depth testing enabled.
* Root position sets each plant's phase. Height controls the bend and
  the trunk and crown move together. Tips have a smaller, faster
  flutter. Motion fades from 22 to 42 m. Two overlapping sets of rings
  perturb the road normals during rain. The animation clock wraps every
  256 seconds, independently of the shorter weather cycle.

The [material graphs](../unreal/Tools/woodland/weather.py) ship in
`unreal/Content/Weather`. To regenerate them, use a disposable checkout
with the six generated `M_NG_` weather materials removed. Keep
`M_NG_Opal` and `SM_SW_RoadLamp`. Build the editor and run the
[generator](../unreal/Tools/north_gate_weather.py) from the repository root.

```sh
bash tools/world_editor.sh build
"${UE_ROOT:-/opt/unreal-engine}/Engine/Binaries/Linux/UnrealEditor-Cmd" \
  "$PWD/unreal/Voxilian.uproject" -unattended -nop4 -nosound \
  -RenderOffscreen -vulkan -AllowCommandletRendering \
  -run=pythonscript -script="$PWD/unreal/Tools/north_gate_weather.py"
```

## Capture record

UE 5.9.0, Linux x86-64 Development, Vulkan SM6, game source `57987a1`,
snapshot `26d9736366cabfb0749430c53bbe0482abe66cc4`, forest seed
45171. The [reference machine](unreal-budgets.md#test-machines) has
an i9-14900K and RTX 5080, driver 620.85.02. Both profiles use 1920 × 1080
at 100% with VSync, dynamic resolution, hardware ray tracing and frame
generation off. The Low pass on this machine leaves the 6 GB VRAM,
16 GB RAM target open.

### What changed in play

I recorded 20 passes with the Overcast sky, default haze and the same
manual exposure for each pair. The two routes share A, so the 200
originals give 19 distinct views per condition and preset. The images
here are WebP copies. The table gives median screen luma on the original
0–255 scale, rounded to one decimal. Each pair reads **dry → rain**.

| Time and quality | Track at A | Seat at C | Forest seat 05 | Fork 08 |
| --- | ---: | ---: | ---: | ---: |
| Afternoon · Epic | 106.9 → 114.6 | 39.5 → 39.7 | 48.2 → 48.2 | 73.1 → 75.5 |
| Afternoon · Low | 29.7 → 30.9 | 60.6 → 60.6 | 57.5 → 57.4 | 25.6 → 28.2 |
| Night · Epic | 71.2 → 84.7 | 30.5 → 30.6 | 51.2 → 51.3 | 51.5 → 54.2 |
| Night · Low | 27.2 → 31.2 | 41.9 → 41.9 | 53.4 → 53.5 | 21.0 → 25.4 |

The [reference walk](unreal-implementation-plan.md#the-reference-walk)
uses a 1.65 m eye height and a 90° field of view. The samples use
half-open pixel rectangles from the upper left. A uses (450,729) to
(849,918), C (427,769) to (1244,855), 05 (550,580) to (1390,655)
and 08 (615,690) to (1310,965). Luma weights are 0.2126, 0.7152 and
0.0722 on the encoded RGB values. The Low road looks particularly dark
under the trees in the afternoon. The sheen in the ruts still shows the
bend in rain. Recheck that edge when tuning Low.

I repeated the shower with `ShowFlag.Translucency 0` for a visual control.
This removes the streaks and can also change the lighting. I compared
the aligned views for visible streaks. On Low the largest absolute RGB
channel difference on the beam above the window was 1 code value.
It was 4 on the oak seat, 1 on the floor at D and 53 through the opening.
At the second bench at night the maximum difference was 1 on Low
and 6 on Epic. Rain showed through the opening without streaks across
either seat. The entrance and both benches remained visible at night.

### Repeatability

The [rain tests](../unreal/Source/Voxilian/Private/NorthGateRainTests.cpp)
check onset, draining, interrupted transitions, the gate, market and both
sides of the eave. The [game tests](../unreal/Source/Voxilian/Private/NorthGateGameTests.cpp)
check all 100 waystation and 70 forest-rest roof columns, the shared
mask, the depth test, the animation clock and the collision-free shower.
I moved the rest in a separate checkout and ran the lighting and rain
tests at Z = −58, −56 and −57. At the original position the draft and
snapshot matched the originals byte for byte.

In a windowed Epic run I pressed **P** at A and held the camera still.
I tracked 96 × 96 pixel patches against the first of 18 frames over 22.47 s
of steady rain. The west crown at (237, 181) moved 4.14 pixels horizontally
and peaked in sample 12. The east crown at (939, 155) moved 3.31 pixels
and peaked in sample 2. The stone foot at (1388, 644) moved under 0.02
pixels. **P** while the pointer was free had no effect. During clearing,
another press built the shower back up. Resetting the walk preserved
the rain.

`bash tools/world_editor.sh test` passed 55 Python tests, the Go and Godot
checks and 57 Unreal checks. The package passed 11 tests across North
Gate, greybox, replay and online entry. An extracted copy completed the
night rain walk without network, checkout or Unreal installation access.
The [site check](roadside-import.md) found all 215 pieces unchanged.

Vulkan still reports [outstanding buffers at exit](north-gate-review.md#startup-and-memory).
In these 20 captures Low logged five warnings per process. Epic logged
six without falling rain and seven with it. In a separate editor run,
the call stacks led to the Vulkan transient buffer allocator. The
effect on long sessions remains unverified.

[![Fork in the forest road in night rain](media/north-gate/weather-fork.webp)](media/north-gate/weather-fork.webp)
