# Daylight at North Gate

[Walk the site](north-gate.md#play-in-unreal) · [See the forest](north-gate-forest.md) · [Review the kit](waystation-kit.md)

From the west side of the road, look for the bright edge of the gable
and follow the dry boards inside. Press **L** with the mouse captured
to switch between **After Rain** and **Overcast**. Both keep the wet
ground, sun direction and exposure. Give the skylight a moment to update.

Press **T** to change the [time of day](north-gate-time.md) independently.
These U4-T4 captures precede the changes to the window and street.
See the [standalone comparison](north-gate-review.md) for the updated walk.

| After Rain | Overcast |
| --- | --- |
| ![Sun on the timber entrance beside two ruts](media/north-gate/after-rain-approach.webp) | ![The same approach in diffuse light](media/north-gate/overcast-approach.webp) |

In the editor open NorthGate, choose the `north_gate` draft and turn off
**Atlas**. Select **North Gate daylight** in the Outliner and search for
`overcast` in Details. Try either button in **Daylight**. Undo restores
the previous lighting. Keep After Rain in the saved reference level.
Use the game camera for the exposure comparison.

## Four stops in the Linux game

| Stop | After Rain | Overcast |
| --- | --- | --- |
| A · Follow the ruts | ![Wet wheel marks at the gate](media/north-gate/after-rain-a.webp) | ![Diffuse road reflections](media/north-gate/overcast-a.webp) |
| B · Look under the eaves | ![Light on the right brace and bench](media/north-gate/after-rain-b.webp) | ![Timber frame in softer light](media/north-gate/overcast-b.webp) |
| C · Find the window | ![Sun on the seat, trees through the opening](media/north-gate/after-rain-c.webp) | ![Dry boards below the shaded opening](media/north-gate/overcast-c.webp) |
| D · Turn back | ![The posts frame the road](media/north-gate/after-rain-d.webp) | ![Soft highlights on the floor](media/north-gate/overcast-d.webp) |

Compare [B with the old lighting](media/north-gate/forest-before-light.webp).
The canopy obscured the original sun. A sweep of 80 directions at the
forecourt helped locate a gap. The [daylight actor](../unreal/Source/Voxilian/Private/NorthGateDaylight.cpp)
holds pitch −20.75° and yaw 61.5°. Its movable sun, real-time skylight,
atmosphere, coastal fog and stationary cloud patterns light the shelter
without extra lamps. These are art settings at fixed EV100 0, with a
90° horizontal field of view and eyes 1.65 m above the floor.

| Setting | After Rain | Overcast |
| --- | ---: | ---: |
| Sun intensity (lux) | 11 | 3.25 |
| Source angle | 2.1° | 14° |
| Temperature (K) | 5,630 | 6,650 |
| Skylight intensity | 6.25 | 9.25 |
| Fog density | 0.038 | 0.056 |

The [two ground materials](../unreal/Tools/woodland/surfaces.py) share
the track mask. Silt crosses the paving edge. The `Rain` parameter is
0.90 in both. Local height between 0.18 and 1.9 cm below grade,
gravel and the broad moisture pattern determine where water smooths
the normals and lowers roughness. The highlights break around grit.
The four paving strips use the same cobblestones as the material test.
The sheltered oak keeps `Wetness` at zero and still reflects some light.
No surface effect moves the walk plane or changes the obstacles.

## Check the light

Use the [Linux capture command](north-gate.md#capture-the-route) on Epic.
Run it twice with After Rain, then once with `-NorthGateSky=Overcast`.
Use a fresh output directory per pass. To isolate one effect, append
one of the following controls to the comma-separated `-ExecCmds` list
on a fresh After Rain run.

| Control | What to check |
| --- | --- |
| `r.LumenScene.Radiosity 0` | Loss of multi-bounce light under the roof |
| `r.ContactShadows 0` | Edge darkening from the sun's 5 cm contact shadows, with the regular shadows still on |
| `ShowFlag.Specular 0` | All specular lighting, including reflections on wet and dry surfaces |

The table uses the original 1920 × 1080 PNGs from the Linux x86-64
Development build on the [reference PC](unreal-budgets.md#test-machines).
The site matched snapshot `f26abed5c70e8e6c3f4dedcc852f04bc7f041ece`.
All passes returned to A after 400 ticks. Render scale was 100%, VSync
off and the capture limit 60 FPS. The WebP images above are for viewing.

For each rectangle average `0.2126 R + 0.7152 G + 0.0722 B` on encoded
8-bit samples. Start at the top left and exclude the right and bottom
edges. This measures a difference in the displayed picture, in byte
values from 0 to 255. The repeat shows how much the picture can vary.

| Region | Left, top, right, bottom | Normal | Repeat | Effect disabled | Result |
| --- | --- | ---: | ---: | --- | ---: |
| B roof | 837, 83, 1159, 248 | 14.5 | 14.5 | Radiosity | 6.8 |
| C window edge | 1290, 270, 1320, 300 | 54.5 | 54.2 | Contact shadows | 64.2 |
| D post edge | 1530, 570, 1560, 600 | 83.2 | 82.9 | Contact shadows | 90.9 |
| A ruts | 535, 800, 860, 935 | 109.6 | 110.1 | Specular | 70.5 |
| A paving | 1031, 838, 1216, 1033 | 94.9 | 96.6 | Specular | 83.4 |
| C floor | 1587, 932, 1748, 1032 | 52.7 | 52.7 | Specular | 44.5 |

The same roof patch measured 14.3 in Overcast. With both
`ShowFlag.GlobalIllumination 0` and `ShowFlag.SkyLighting 0` it fell
to 0.0. The U4 Low check used direct shadows at quality 2 and
a sky multiplier of 0.125 to compensate for the missing occlusion.
The [current Low preset](north-gate-quality.md#what-changed) uses
distance field occlusion and a brighter sky. Both tests used the
reference GPU.
Testing the 6 GB target still requires the smaller machine.

## Watch the turn

Use the [Tour pass](north-gate.md#capture-the-route) with a screen
recorder. In the two 24-second recordings, look back past the right
post during the turn at the bench. In After Rain the sun patch stays
on the boards as the view rotates. Overcast softens the line at the
eaves. The ruts catch pieces of sky as the camera turns towards the
gate. The town visible through the gate still uses blockout geometry.

Early window recordings occasionally showed an old frame. A cold
start also showed this without PNG readback. A repeat with a warm
cache and no readback removed the flashes in both 1,440-frame
recordings. Check the first pass separately when measuring performance.

Run `bash tools/world_editor.sh site` to check the saved lights, cloud
instances and paving offline. `bash tools/world_editor.sh test` exercises
both presets, the camera and the shared movement cases. The
[placement recipe](north-gate-placement.md) also rebuilds the two cloud
instances from the engine sky in a separate working copy.

## Inn lanterns

Walk south through the gate and take either side of the market. Each
side has two inns. Walk to the far wall and turn back towards the door.
Look for the [stone floor leading outside](media/north-gate/inn-nw-exit.webp)
and press **L** to try both skies.

| Before | With lanterns |
| --- | --- |
| [![Northwest room with only the entrance floor visible](media/north-gate/inn-nw-before.webp)](media/north-gate/inn-nw-before.webp) | [![A lamp lights the floor and the oak boards at the back](media/north-gate/inn-nw-final.webp)](media/north-gate/inn-nw-final.webp) |
| [![The far end of the northeast room disappears in shadow](media/north-gate/inn-ne-before.webp)](media/north-gate/inn-ne-before.webp) | [![Two lamps pick out courses of cobbles along the long wall](media/north-gate/inn-ne-final.webp)](media/north-gate/inn-ne-final.webp) |

The two long rooms each use two 66 lm lanterns at 1.90 m above the
floor. Each low room has one 38 lm lantern at 1.42 m. The
[glass, iron guard and copper hood](media/north-gate/inn-lamp.webp) fit
inside the timber, keeping every walkable square clear. Each opening
has a 26 × 38 cm rectangular light 9 cm in front of the wall, tilted
15° down. All six lights use 3100 K and cast shadows. The sun, skylight and
camera exposure are unchanged.

The comparisons use the [market draft](north-gate-review.md#corner-posts)
before and after installing the lanterns and adjusting the grain on the
plank walls. A temporary script positioned the camera in Unreal's Linux
`-game` mode at 1920 × 1080 on the reference PC. Both passes used a
1.65 m eye height and 90° horizontal field of view. The table
gives the median of the [encoded values](#check-the-light) in the PNGs,
before → after. It excludes the first 108 rows to skip the HUD. Coordinates
are metres in the draft. Yaw starts at north and increases towards east.

| Room | X, Z | Yaw, pitch | Epic · After Rain | Low · Overcast |
| --- | --- | --- | ---: | ---: |
| Northwest | −15.60, −11.63 | 19°, −6° | 1.4 → 45.4 | 36.1 → 66.1 |
| Southwest | −15.42, 11.63 | 157°, −7° | 0.9 → 42.9 | 37.2 → 58.9 |
| Northeast | 13.55, −15.32 | 160°, −6° | 11.0 → 57.6 | 39.5 → 55.7 |
| Southeast | 13.62, 15.26 | 18°, −5° | 6.0 → 66.4 | 39.7 → 79.9 |

Run `bash tools/world_editor.sh site` to check the saved lights against
the [placement list](../unreal/Tools/woodland/lanterns.py).
`Voxilian.Runtime.NorthGateStart` checks the air and oak on either side
of the fittings and verifies that the lights disappear in the
[greybox](north-gate.md#standalone-linux-walkthrough).
