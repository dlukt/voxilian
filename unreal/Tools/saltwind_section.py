"""Centimetre-scale cross-section for the rotating light test. No gameplay collision."""

import math
import random
from itertools import pairwise

import unreal as ue


class Section:
    """Extrude convex X/Z profiles along Y. Follow the true face length in UV0."""

    def __init__(self):
        self.vertices, self.normals, self.uv, self.tris = [], [], [], []

    def face(self, corners, normal):
        start = len(self.vertices)
        for i, (x, y, z, u, v) in enumerate(corners):
            self.vertices.append(ue.Vector(x, y, z))
            self.normals.append(ue.Vector(*normal))
            self.uv.append(ue.Vector2D(u / 100, v / 100))
            if i >= 2:
                self.tris.append(ue.IntVector(start, start + i - 1, start + i))

    def prism(self, profile, left, right, v, u=100):
        for (x, z), (a, b) in zip(profile, profile[1:] + profile[:1]):
            length = math.hypot(a - x, b - z)
            self.face([(x, left, z, u + left, v), (x, right, z, u + right, v),
                       (a, right, b, u + right, v - length), (a, left, b, u + left, v - length)],
                      ((z - b) / length, 0, (a - x) / length))
            v -= length
        self.face([(x, left, z, x, -z) for x, z in profile], (0, -1, 0))
        self.face([(x, right, z, -x, -z) for x, z in reversed(profile)], (0, 1, 0))

    def spawn(self, material):
        actors = ue.get_editor_subsystem(ue.EditorActorSubsystem)
        actor = actors.spawn_actor_from_class(ue.DynamicMeshActor, ue.Vector(0, 0, 0))
        mesh = actor.get_dynamic_mesh_component()
        mesh.set_tangents_type(ue.DynamicMeshComponentTangentsMode.AUTO_CALCULATED)
        buffers = ue.GeometryScriptSimpleMeshBuffers()
        buffers.vertices, buffers.triangles = self.vertices, self.tris
        buffers.normals, buffers.uv0 = self.normals, self.uv
        mesh.get_dynamic_mesh().append_buffers_to_mesh(buffers)
        mesh.set_material(0, material)
        return mesh


def roof(slate, copper, rng):
    # The five joint rows and staggered cuts are measured on the 150 cm slate tile.
    courses = [
        (14.6, [9, 25, 42, 58, 78, 94, 110, 126, 143]),
        (28.3, [2, 18, 34, 51, 67, 86, 102, 119, 135]),
        (41.5, [11, 27, 43, 60, 79, 95, 112, 128, 144]),
        (55.5, [13, 29, 44, 64, 81, 97, 114, 130, 146]),
        (69.1, [2, 18, 34, 51, 67, 87, 103, 119, 136]),
    ]
    top = 0
    for lip, joints in courses:
        cuts = [-120] + [n + shift for shift in (-150, 0) for n in joints if -119 < n + shift < 119] + [120]
        for left, right in pairwise(cuts):
            down = lip + rng.uniform(-0.45, 0.45)
            x, z = 30 - down * 0.866, 150 - down * 0.5
            back = 30 - (top - 1) * 0.866
            high = 150 - (top - 1) * 0.5
            slate.prism([(x, z), (back, high - 1.1), (back, high - 2.45),
                         (x + 0.38, z - 1.55), (x, z - 1.2)], left, right, down, u=0)
        top = lip

    # Folded cap with a raised double lock every 60 cm. Leave a real return at both lips.
    bends = [(15, 143), (15.6, 145), (27.5, 152), (29, 152.6),
             (31, 152.6), (32.5, 152), (44.4, 145), (45, 143)]
    seams = [-123, -66, -6, 54, 114, 123]
    for i, (start, end) in enumerate(pairwise(seams)):
        for y0, y1, rise in [(start, end, 0), (start - 0.5, start + 0.5, 0.85)]:
            v = 32 + i * 19
            for (x, z), (a, b) in pairwise(bends):
                copper.prism([(x, z + rise), (a, b + rise), (a, b - 1), (x, z - 1)],
                             y0, y1, v, u=i * 23)
                v -= math.hypot(a - x, b - z)


def moss_patch(moss, centre, span, rng):
    # Vary both the footprint and the crest. Sink the outside vertices into the paving.
    for i in range(-span, span + 1):
        y = centre + 0.6 * i
        scale = math.sqrt(1 - (i / span) ** 2) * (1 + 0.23 * math.sin(i / 3))
        depth = scale * rng.uniform(5.5, 8)
        height = scale * rng.uniform(1.5, 3.8)
        for j in range(9):
            x = 1 - (depth + 1) * (1 - j / 8)
            z = height * math.sin(1.7 * j / 8) ** 0.6 + rng.uniform(-0.3, 0)
            k = len(moss.vertices)
            moss.vertices.append(ue.Vector(x, y, z))
            angle = 1.35 - 0.17 * j
            moss.normals.append(ue.Vector(-math.sin(angle), 0, math.cos(angle)))
            moss.uv.append(ue.Vector2D(y / 100, -x / 100))
            if j and i > -span:
                moss.tris.extend([ue.IntVector(k - 10, k - 1, k), ue.IntVector(k, k - 9, k - 10)])


def section(materials):
    rng = random.Random(391)
    parts = {role: Section() for role, state in materials if state == "rain"}
    stone, wood = parts["limestone"], parts["oak"]
    # Recessed bed joints and lightly dressed arrises on two 40 cm courses.
    for low, cuts in [(0, [-100, -43.6, 31.6, 68.9, 100]), (40, [-100, -73, -6.6, 55, 100])]:
        for left, right in pairwise(cuts):
            x = rng.uniform(-0.65, 0.65)
            stone.prism([(x, low + 0.8), (x, low + 39.2), (x + 0.7, low + 40),
                         (30, low + 40), (30, low), (x + 0.8, low)], left, right, 79.2 - low)
    wood.prism([(-8, 81.5), (-8, 110.6), (-7.6, 111.5), (-6.5, 112), (33, 112),
                (33, 80), (-6.2, 80), (-7.4, 80.5)], -111, 111, 54)
    wood.prism([(-25, 115), (-25, 116), (30, 147.3), (40, 141), (40, 112), (-21, 112)],
               -116, 116, 97)
    roof(parts["slate"], parts["copper"], rng)
    parts["soil"].prism([(-121, -15), (-121, -2.4), (38, -2.4), (38, -15)], -126, 126, 12.6)
    parts["cobbles"].prism([(-109, -3), (-109, -0.5), (-108.5, 0), (0, 0), (0, -3)],
                           -115, 115, 112)
    for centre, span in [(-86, 20), (-71, 6), (31, 14), (80, 14), (89, 11)]:
        moss_patch(parts["moss"], centre, span, rng)
    for role, geometry in parts.items():
        geometry.spawn(materials[role, "rain"])
