"""Four flush paving strips fitted between the threshold and the existing road."""

import math

from .geometry import Mesh, unit

# Centimetres relative to the waystation origin. Opposite strips deliberately
# share the same UV function rather than restarting the scan at each edge.
STRIPS = {
    "Approach": (-500, -800, 500, -500),
    "Rear": (-500, 300, 500, 600),
    "North": (400, -500, 500, 300),
    "South": (-500, -500, -400, 300),
}
SAMPLES = 96
STEP = 4


def paving(strip, heights):
    if len(heights) != SAMPLES ** 2:
        raise ValueError("Invalid paving height map")

    def sample(u, v):
        i, j = (math.floor(w / 1.5 * SAMPLES) % SAMPLES for w in (u, v))
        return heights[i + j * SAMPLES] / 255

    x0, y0, x1, y1 = STRIPS[strip]
    cols = (x1 - x0) // STEP + 1
    rows = (y1 - y0) // STEP + 1
    points = []
    coords = []
    for y in range(y0, y1 + 1, STEP):
        for x in range(x0, x1 + 1, STEP):
            # Gently bend the courses. Never change the gameplay surface or
            # raise the joints with another strip, the threshold or the road.
            u = (x + 5.2 * math.sin(y / 97) + 2.7 * math.cos((x - y) / 61)) / 100
            v = (-y + 6.7 * math.cos(x / 113) + 3.2 * math.sin((x + y) / 75)) / 100
            edge = min(1, min(x - x0, x1 - x, y - y0, y1 - y) / 10)
            z = 2 * edge * (sample(u, v) - 0.65)
            points.append((x, y, z))
            coords.append((u, v))

    mesh = Mesh()
    vertices, triangles = [], []
    mesh.sections["Cobbles"] = vertices, triangles
    for i, coord in enumerate(coords):
        row, col = divmod(i, cols)
        a = i - 1 if col else i
        b = i + 1 if col + 1 < cols else i
        c = i - cols if row else i
        d = i + cols if row + 1 < rows else i
        normal = unit(((points[a][2] - points[b][2]) / ((b - a) * STEP),
                       (points[c][2] - points[d][2]) / ((d - c) * STEP / cols), 1))
        vertices.append((points[i], normal, coord))
        if col and row:
            triangles.extend([(i - cols - 1, i, i - cols), (i - cols - 1, i - 1, i)])

    # A shallow skirt and solid underside hide the cut edge at the pad.
    last = len(points) - 1
    outline = [*range(cols - 1), *range(cols - 1, last, cols),
               *range(last, last - cols + 1, -1), *range(last - cols + 1, 0, -cols)]
    centre = ((x0 + x1) / 2, (y0 + y1) / 2, -14)
    for i, j in zip(outline, outline[1:] + outline[:1]):
        p, q = points[i], points[j]
        a, b = (*p[:2], -14), (*q[:2], -14)
        mesh.face("Cobbles", [p, a, b, q], [(0, 0), (0, 14), (STEP, 14), (STEP, 0)])
        mesh.face("Cobbles", [b, a, centre], [b[:2], a[:2], centre[:2]])
    return mesh
