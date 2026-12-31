# Day and night on the forest road

Walk north from [A](unreal-implementation-plan.md#the-reference-walk). On
the right, a hanging lamp marks the waystation entrance. The second lamp
sits under the western eave of the forest rest. Beyond it, follow the
ruts to the fork. The lamps do not mark the destination or change the
collision map.

[![North Gate in moonlight](media/north-gate/time-gate.webp)](media/north-gate/time-gate.webp)

## Change the light

In the [North Gate game](north-gate.md#play-in-unreal), click to capture
the pointer. Press **T** to advance one step. Press **L** to change the
cloud layer. These controls are independent. The label shows the target
time. Each change takes six seconds. Pressing either key again starts
from the current light. **R** returns to the gate and keeps the lighting.
Release the pointer with **Tab** to pause movement and ignore light keys.

| Time | Clear sky · source angle above horizon | Fog density · clear / overcast | Exposure compensation | Lamps |
| --- | ---: | ---: | ---: | ---: |
| Afternoon · start | 20.75° | 0.038 / 0.056 | 0 EV | Off |
| Night | 39° | 0.040 / 0.056 | +1.4 EV | 76 lm |
| Dawn | 9° | 0.067 / 0.082 | +0.25 EV | 16% |
| Midday | 54° | 0.025 / 0.042 | −0.5 EV | Off |

Open `/Game/Maps/NorthGate` in the editor and select **North Gate daylight**.
Set **Fog Scale** and **Exposure Offset** in Details, then click the time
and sky buttons. The level viewport shows the directional light, sky and
haze. Use Play for the manual camera exposure and the hanging lamps.
Keep the saved comparison level at Afternoon, After Rain, scale 1 and
offset 0.
Opening the map leaves the saved component values in place.

## Repeat the walk

Run this from the [Linux package](north-gate.md#capture-the-route) in
a fresh output directory for each pass. Use the same quality for a pair.

```sh
out=$(mktemp -d "$PWD/../night.XXXXXXXX")
./Voxilian.sh -UserDir="$out" -NorthGateRun=Capture -NorthGateForest \
  -NorthGateTime=Night -NorthGateSky=AfterRain -NorthGateFog=1 -NorthGateEV=0 \
  -windowed -ForceRes -ResX=1920 -ResY=1080 -NoVSync -benchmark -fps=30 \
  -ExecCmds="r.ScreenPercentage 100,r.DynamicRes.OperationMode 0,t.MaxFPS 60"
```

* Omit `-NorthGateForest` for A–D. The original loop takes 400 movement
  steps, the forest loop 1,200. Stills go to `Saved/Screenshots/Linux`
  under the output directory after a 60-frame hold at each stop.
* Use `Dawn`, `Midday`, `Afternoon` or `Night`. Pair any time with
  `AfterRain` or `Overcast`. Fog is a multiplier from 0 to 2. Exposure
  adds −2 to +2 stops to the preset. The camera does not adapt to the
  direction of the view.
* Use `-NorthGateRun=Tour -NorthGateCycle -NorthGateTime=Afternoon`
  for a time lapse along A–D. The cycle holds each preset for two seconds
  and blends to the next over six. Omitting the start time begins at dawn.
  Use `-NorthGateCycle` alone to stay at A or to walk by hand.
  The fixed 30 Hz clock above is for image comparisons. Use the
  [uncapped procedure](unreal-budgets.md#standalone-acceptance) for timing.

## Same camera, different light

| Linux game · Epic | Entrance B | Bench C | Forest rest on the way back |
| --- | --- | --- | --- |
| Dawn | ![First light at the entrance](media/north-gate/time-dawn-door.webp) | ![Sun on the jamb](media/north-gate/time-dawn-bench.webp) | ![Rest under the trees](media/north-gate/time-dawn-rest.webp) |
| Midday | ![Posts framing the seat](media/north-gate/time-midday-door.webp) | ![The end of the bench in sunlight](media/north-gate/time-midday-bench.webp) | ![Returning from the fork](media/north-gate/time-midday-rest.webp) |
| Night | ![Lamp over the opening](media/north-gate/time-night-door.webp) | ![The seat against the cool window](media/north-gate/time-night-bench.webp) | ![A warm light against the forest](media/north-gate/time-night-rest.webp) |

| Overcast night · Low | |
| --- | --- |
| ![Dry seat under the open roof](media/north-gate/time-seat.webp) | ![Wheel marks leading to the fork](media/north-gate/time-fork.webp) |

## What changes during the pass

The [rig](../unreal/Source/Voxilian/Private/NorthGateDaylight.cpp) uses one
movable directional source for both sun and moon. It blends the source
intensity in stops, takes the short turn in yaw and interpolates
the three parameters of the [two cloud layers](../unreal/Tools/north_gate_daylight.py).
The broad warm light at dawn and the cool night light are art settings.
The afternoon keeps the [U4 angles and exposure](north-gate-light.md).

Radiance from the afternoon initially lingered on the path into the night.
The camera now lets the light change before raising the night exposure.
While the light moves and for two seconds afterwards, the
[game camera](../unreal/Source/Voxilian/Private/NorthGateGame.cpp) raises
[Lumen Final Gather Lighting Update Speed](https://dev.epicgames.com/documentation/en-us/unreal-engine/lumen-global-illumination-and-reflections-in-unreal-engine#lumenlightingupdatespeed)
to 4. A fixed pass uses the default update cost.

The [lamp](../unreal/Tools/road_lamp.py) hangs from an iron chain.
A copper hood covers eight opal panes. The point source at 2.81 m
uses 2,380 K and casts shadows. The glass glows. Disabling shadow casting on
the fixture lets the point light reach the posts and the floor. Its lowest point is 2.56 m above the floor.
The rig looks up the two [tie joints](roadside-import.md) on the visible
site at game start. This keeps the lamp with the rest after a move.
The greybox gets neither fixture. The [inn lanterns](north-gate-light.md#inn-lanterns)
remain independent. To regenerate the lamp in a disposable copy, remove
only the two lamp packages in `Content/Weather` there and run the
`road_lamp.py` Python commandlet with `-AllowCommandletRendering -RenderOffscreen -vulkan`.

## Capture log

U6-T1, Linux x86-64 Development, UE 5.9.0, Vulkan SM6. Source `cca19ae`,
snapshot `26d9736366cabfb0749430c53bbe0482abe66cc4`, forest seed 45171.
The [reference PC](unreal-budgets.md#test-machines) ran Arch Linux,
i9-14900K, RTX 5080, driver 620.85.02. Both profiles used this PC.
All images come from the packaged game at 1920 × 1080, 100% scale,
90° horizontal field of view, eye height 1.65 m. TSR on, VSync,
dynamic resolution, hardware ray tracing and frame generation off.
The tests used new settings directories and the same camera scripts.
All eleven quality groups are at 3 for Epic, 0 for Low. Low keeps
shadows at quality 2 and omits Lumen and volumetric fog.

The four times with broken clouds and a second night with full cloud
cover each ran on both routes and both settings. The 20 runs returned to
A with 200 full-resolution stills. Both routes include the starting shot,
so there are 19 distinct views per condition. The tables above use WebP
copies of selected frames.

Here are reference values for comparing later builds. Each number is the
median of `0.2126 R + 0.7152 G + 0.0722 B` in the output PNG on a scale
of 0–255. They locate changes in the image. Judge visibility in the
walk itself, especially on the shadowed road on Low.

| Preset | Quality | A trees | A road | B entrance | C seat | D path | Rest seat | Fork |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Dawn | Epic | 30.5 | 68.5 | 26.5 | 18.0 | 70.6 | 31.5 | 43.4 |
| Dawn | Low | 27.8 | 16.0 | 38.1 | 36.9 | 27.0 | 37.1 | 14.8 |
| Midday | Epic | 49.4 | 162.9 | 54.7 | 38.0 | 175.3 | 56.9 | 144.5 |
| Midday | Low | 33.0 | 110.4 | 51.7 | 52.7 | 129.5 | 52.4 | 105.4 |
| Afternoon | Epic | 41.8 | 106.1 | 63.5 | 48.3 | 118.6 | 53.3 | 71.0 |
| Afternoon | Low | 34.4 | 26.0 | 58.4 | 55.3 | 51.0 | 51.7 | 24.0 |
| Night | Epic | 20.8 | 59.3 | 38.8 | 25.4 | 64.5 | 46.7 | 41.8 |
| Night | Low | 25.4 | 20.0 | 39.2 | 31.6 | 36.7 | 45.7 | 17.2 |
| Overcast night | Epic | 32.0 | 82.2 | 46.4 | 30.3 | 85.0 | 50.9 | 54.1 |
| Overcast night | Low | 34.1 | 28.6 | 47.9 | 41.9 | 40.7 | 53.4 | 24.6 |

Pixel rectangles `(left, top, right, bottom)` start at the upper left and
exclude the far edges. In table order they are `(55,280,385,525)`,
`(450,729,849,918)`, `(723,408,1197,773)`, `(427,769,1244,855)`,
`(554,560,1327,640)`, `(550,580,1390,655)` at Forest-05 and
`(615,690,1310,965)` at Forest-08.

The darkest route in the table is Low at dawn. The ruts still catch
light, with cobbles on the right at A and the undergrowth framing the
fork. At night the lanterns pick out the entrance posts and the bench
boards while the tree trunks remain dark. From D the line of cobbles
is visible between the two bases.

### Moving light

I also recorded three `Tour` passes with `-DumpMovie -NorthGateCycle`.
The gallery below uses the game's original frame numbers, starting at
zero. Each A–D pass ran through four changes. The longer forest walk
started at dawn, changed twelve times and returned to the gate.
The 30 fps clips omit 32 startup frames and the shutdown frames.

| A–D · Epic from afternoon | A–D · Low from midday and forest · Epic from dawn |
| --- | --- |
| ![Evening light at the entrance](media/north-gate/time-turn-b.webp) B · frame 171, the lamp comes on | ![Road between the posts](media/north-gate/time-turn-d.webp) D · frame 534, the road from inside on Low |
| ![A dark tree trunk in the opening](media/north-gate/time-turn-c.webp) C · frame 337, the window before sunrise | ![Shelter at dusk](media/north-gate/time-turn-rest.webp) Forest-04 · frame 589, the lamp under the eave |

The largest change in mean frame brightness during the stationary part
of a shot was at C on Low. A strip of sun crossed the stonework and
left the bench as the sun moved. In the forest, the return turn briefly
faces the dark canopy before the track comes back into view.

I also used the keys in a separate game window. With the pointer free,
**T** and **L** had no effect. After a click the game cycled through the
four times and accepted a sky change during a fade. **R** kept the
lighting. In a separate Epic run at A, the light settled after dusk
without the earlier sustained glare on the road.

### Regression checks

* In a disposable editor session, undo and redo restored the sun angle,
  light intensities, fog and cloud material after changing the time and
  sky. Undo also restored the previous preset after a denser dawn.
* I applied the rest at north edges −58, −56 and −57 in turn in a
  separate checkout. The [game test](../unreal/Source/Voxilian/Private/NorthGateGameTests.cpp)
  checked both mounts and head clearance on each fitted map. The draft
  had air across the three-metre aisle and both approaches. Returning to
  −57 restored the exact draft and runtime bytes.
* `bash tools/world_editor.sh test` passed the Go and Godot checks, 55
  Python tests and 53 Unreal tests, including the forced greybox. The
  nine game, greybox, replay and online tests passed in the package.
  The placement check found 215 unchanged pieces. The published world
  and Saltwind map are unchanged.

The [Vulkan buffer warnings on shutdown](north-gate-review.md#startup-and-memory)
persist, six on Epic and five on Low. The Low images show the reference
machine at different settings. The 6 GB device check remains open.
