"""Fetch the pinned Poly Haven inputs and pack UE texture data for a forest rebuild."""

import json

import numpy as np
from PIL import Image
from woodland.land import EAST, NORTH, ROADS, SOUTH, WEST, Relief, wheel
from woodland.library import MANIFEST, ROOT, files

OUT = ROOT / "unreal/Saved/Saltwind/Woodland"


def channels(role):
    inputs = files(role, download=True)
    pixels = {}
    for kind, source in [("N", "nor_dx"), ("ORM", "arm"), ("BC", "Diffuse")]:
        with Image.open(inputs[source]) as im:
            pixels[kind] = np.array(im.convert("RGB"))
    if len({a.shape for a in pixels.values()}) != 1:
        raise ValueError(f"{role} has mismatched UV maps")
    # These are dielectrics. Suppress stray blue caused by JPEG cross-talk.
    pixels["ORM"][:, :, 2] = 0
    if "Alpha" in inputs:
        with Image.open(inputs["Alpha"]) as im:
            opacity = np.asarray(im)
        if opacity.ndim == 3:
            opacity = opacity[:, :, 0]
        if opacity.dtype == np.uint16:
            opacity = (opacity / 257).round().astype(np.uint8)
        pixels["BC"] = np.dstack((pixels["BC"], opacity))
    return pixels


def saturate(values):
    return np.clip(values, 0, 1)


def noise(x, z, spacing, seed):
    lattice = np.random.default_rng(seed).uniform(-1, 1, (128, 128))
    u, v = x / spacing, z / spacing
    i, j = np.floor(u).astype(int), np.floor(v).astype(int)
    a, b = u-i, v-j
    a, b = a*a*(3-2*a), b*b*(3-2*b)

    def row(y):
        return (1-a)*lattice[y % 128, i % 128] + a*lattice[y % 128, (i+1) % 128]

    return (1-b)*row(j) + b*row(j+1)


def trail(x, z, relief):
    """Continuous weights across 100 × 77 m. One texel covers about 5 cm."""
    distance = np.minimum.reduce([np.maximum(np.maximum(a-x, x-b), np.maximum(c-z, z-d))
                                  for a, b, c, d in ROADS])
    swales = noise(x, z, 7.3, 83)
    broad = noise(x, z, 1.68, 11) + .64*noise(x, z, .77, 12)
    grain = noise(x, z, .26, 13) + .59*noise(x, z, .067, 14)
    variation = .36*broad + .27*grain + .38*swales
    ruts = np.exp(-(wheel(x, z, np.sin)/.186)**2) * saturate((z+82)*.53)
    shoulder = saturate(.39-distance*.73+variation)
    soil = saturate(.17-.18*distance+.26*broad+.21*grain+.68*ruts)
    # Gravel at the turnout. Fine mud in the ruts. Patchy film pools there
    # and at the edge of the paving, with the driest duff outside the path.
    spur = saturate(1 - np.maximum(0, abs(z+31)-4.5)*.8) * saturate((x+4)*.35)
    shoulder = np.maximum(shoulder, spur * saturate(1.6-x))
    soil *= 1-.7*spur
    wet = shoulder*saturate(.24+.36*broad+.15*grain+.83*ruts+.21*spur)
    # Water settles in the bowl where the four draft pins sum below
    # datum. The remaining higher ground carries intermittent bare patches.
    h = sum(k*saturate(1-((x-u)**2+(z-v)**2)/r2)**2 for u, v, k, r2 in relief.pins)
    basin = saturate(-h*1.5 + .21*grain) * saturate(-h*8)
    patches = saturate(variation-.22)*saturate(distance)
    shoulder = np.maximum(shoulder, saturate(basin+patches))
    soil = np.maximum(soil, saturate(basin*2+patches))
    wet = np.maximum(wet, saturate(basin+.18*patches))
    value = saturate(.56+.24*broad+.17*grain+.24*swales-.27*basin)
    return np.stack((shoulder, soil, wet, value), axis=-1)


def main():
    OUT.mkdir(exist_ok=True, parents=True)
    for role in MANIFEST:
        for kind, data in channels(role).items():
            Image.fromarray(data).save(OUT / f"T_NG_{role}_{kind}.png", compress_level=2)
    size = 2048
    relief = Relief(json.loads((ROOT / "worldbuilding/north_gate.json").read_text()))
    mask = np.empty((size, size, 4), dtype=np.uint8)
    steps = (np.arange(size)+.5) / size
    x = WEST + steps * (EAST-WEST)
    for start in range(0, size, 64):
        z = NORTH + steps[start:start+64, None]*(SOUTH-NORTH)
        mask[start:start+64] = np.round(255*trail(x, z, relief))
    Image.fromarray(mask).save(OUT / "T_NG_TrackWeights.png", compress_level=2)
    print(f"Prepared {len(MANIFEST)} Poly Haven surfaces and the North Gate weight map")


if __name__ == "__main__":
    main()
