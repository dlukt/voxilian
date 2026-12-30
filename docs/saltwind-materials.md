# Saltwind material board

The road should look wet enough to make the shelter inviting. Keep the
oak floor dry behind the drip line. Let a narrow strip of green copper
catch the eye above the slate. Reserve moss for joints that stay damp.
The [North Gate walk](north-gate.md#packaged-captures) fixes the scale
and sightlines for this study.

[![Saltwind concept with oak shelter, limestone wall and slate roof](media/saltwind-waystation-concept.png)](media/saltwind-waystation-concept.png)

*Generated concept.* Use the stone, wood and roof as visual references.
Keep the playable draft's open entrance, broad window, bench and level
threshold. The agreed approach uses wet cobbles and dry boards.

## Seven surfaces

Each square shows **one full colour tile**. The captions give physical
width × height. Compare grain, joint spacing and stone size at those
dimensions. Wetness, highlights and shadows come from the material and
lighting in Unreal. The samples below are source references.

| 01 · Shell limestone | 02 · Oak grain | 02 · Weathering guide | 03 · Slate |
|---|---|---|---|
| [![Dressed stone courses](media/saltwind/limestone.webp)](https://polyhaven.com/a/medieval_blocks_03) | [![Long oak grain and knots](media/saltwind/oak.webp)](https://polyhaven.com/a/oak_wood_planks) | [![Worn board edges](media/saltwind/wear.webp)](https://polyhaven.com/a/wooden_planks) | [![Lapped grey slates](media/saltwind/slate.webp)](https://polyhaven.com/a/grey_roof_tiles_02) |
| 200 × 200 cm | 120 × 120 cm | 200 × 200 cm | 150 × 150 cm |
| **04 · Oxidized copper** | **05 · Cobbles** | **06 · Soil** | **07 · Moss** |
| [![Copper with green patina](media/saltwind/copper.webp)](https://ambientcg.com/a/Metal058C) | [![Damp stone paving](media/saltwind/cobbles.webp)](https://polyhaven.com/a/cobblestone_floor_04) | [![Compacted dark earth](media/saltwind/soil.webp)](https://polyhaven.com/a/brown_mud_02) | [![Close moss and stems](media/saltwind/moss.webp)](https://ambientcg.com/a/Moss001) |
| 60 × 60 cm, design scale | 150 × 150 cm | 130 × 130 cm | 45 × 45 cm |

### Walk the palette

- **A · Road.** Keep the rounded cobble tops visible through a thin film
  of water. Gather soil in the wheel tracks and at the edges. Break up
  the seam between paving and earth with individual stones and grit.
- **B · Entrance.** Turn the oak grain along each post and brace. Use
  the first wood sample for grain and the second for wear. Lose the
  varnish. Leave an uneven line of dark splash marks on the feet.
  Stagger the slate edges. Fold the copper over the ridge and let small
  worn areas expose the metal through the patina.
- **C · Bench.** Keep the stone courses level across the window returns.
  Lift the cut faces toward the warm, pale [shell limestone study](media/saltwind/shell-limestone.png).
  Use the scan for block spacing and relief. Keep the floor and seat
  matte beneath the roof. Model end grain transitions and chipped edges
  where they alter the silhouette.
- **D · Looking out.** Keep the return path clear. Confine moss to the
  shaded face of a footing and a few wet joints. Carry the change from
  dry wood to wet stone through the fixed-exposure turn toward the road.

## Sources and permissions

The eight texture sets use CC0 1.0 under the [Poly Haven](https://polyhaven.com/license)
and [ambientCG](https://docs.ambientcg.com/license/) asset terms. Those
terms allow adaptation, redistribution and commercial use without
mandatory credit. The swatches are 448 px WebP copies of the colour maps.
The [source manifest](../unreal/Tools/saltwind_sources.json) pins the
artists, download IDs, tile spans and SHA-256 of every selected map.

| Source | Credit | Use in the scene |
|---|---|---|
| [Medieval Blocks 03](https://polyhaven.com/a/medieval_blocks_03) | Rob Tuytel | Masonry reference. The stone species is unspecified. |
| [Oak Wood Planks](https://polyhaven.com/a/oak_wood_planks) | Dimitrios Savva | Grain on beams, bench and floor |
| [Wooden Planks](https://polyhaven.com/a/wooden_planks) | Charlotte Baglioni, photography · Dario Barresi, processing | Wear and dry edges |
| [Grey Roof Tiles 02](https://polyhaven.com/a/grey_roof_tiles_02) | Rob Tuytel | Slate courses and colour |
| [Metal 058 C](https://ambientcg.com/a/Metal058C) | ambientCG (Lennart Demes) | Ridge. This procedural texture has no measured span. Use a 60 cm repeat across a flat sheet before folding. |
| [Cobblestone Floor 04](https://polyhaven.com/a/cobblestone_floor_04) | Rob Tuytel | Road and approach |
| [Brown Mud 02](https://polyhaven.com/a/brown_mud_02) | Rob Tuytel | Ruts and exposed soil |
| [Moss 001](https://ambientcg.com/a/Moss001) | ambientCG (Lennart Demes) | Small sheltered patches |

### Generated references

The [limestone sample](media/saltwind/shell-limestone.png) is an original
1254 × 1254 ChatGPT Images colour study for a 2 × 2 m wall. It was the
image reference for the [1672 × 941 concept](media/saltwind-waystation-concept.png).
Both originals are retained byte for byte with their [image records](media/saltwind/generated.json),
[wall prompt](media/saltwind/shell-limestone.txt) and
[scene prompt](media/saltwind/waystation.txt). The tool did not expose a
model version. Keep these project references separate from the CC0 maps.
Neither is approved for shipping. Revisit usage and disclosure before
including any generated pixels in a build.

## Reproduce the sources

From the repository root, run the first command once with Python 3 and
internet access. The second verifies the local files offline.

```sh
python3 unreal/Tools/saltwind_sources.py
python3 unreal/Tools/saltwind_sources.py --check
```

The [downloader](../unreal/Tools/saltwind_sources.py) checks 34 JPEGs
in `build/saltwind/1k/` and the two generated originals. Each JPEG is
1024 × 1024. Poly Haven filenames follow `<id>_<channel>_1k.jpg`.
For ambientCG use `<id>_1K-JPG_<channel>.jpg` inside `<id>_1K-JPG.zip`.
The manifest lists the channel names. To remake a swatch, run
`cwebp -q 93 -m 6 -sharp_yuv -resize 448 448 INPUT.jpg -o OUTPUT.webp`
on its `diff` or `Color` file.

## Unreal import targets

Use one UV set per aligned tile, U along the grain or course. Repeat once
per listed span in Unreal centimetres. Keep mipmaps and wrapping on both
axes. Leave the [editor preview cache](world-editor.md#optional-pbr-preview)
independent. The source set stays outside the cook until the material tests.

| Input | UE 5.9 setting | Material input |
|---|---|---|
| `diff` or `Color` | Default compression, sRGB on | Base Color |
| `nor_dx` or `NormalDX` | Normalmap compression, sRGB off, green flip off | Tangent-space Normal |
| `arm` or packed masks | Masks compression, sRGB off | R ambient occlusion, G roughness, B metallic |
| `disp` or `Displacement` | Linear grayscale, sRGB off | Height reference for joints and blending |

For copper, pack white in R, `Roughness` in G and `Metalness` in B.
For moss, pack `AmbientOcclusion` in R, `Roughness` in G and black in B.
Keep exposed copper and patina distinct in the mask. Vary wetness with
drainage and shelter coverage. See the [wall comparison](saltwind-wall.md)
for the scan decision, the [moving light test](saltwind-surface-test.md)
for the assembled finishes and the [resolution comparison](saltwind-resolution.md)
for the selected Unreal packages and measured texture memory.
