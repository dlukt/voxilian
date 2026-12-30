"""The last five metres of the approach, up to the existing town wall."""

from waystation.geometry import Mesh
from waystation.masonry import moss


def approach():
    # Coordinates are already in UE centimetres. Keep all of the six-metre
    # cobbled opening clear to 4 m. The town continues in the atlas at X=1900.
    m = Mesh(532)
    rnd = m.rng.uniform
    m.face("Cobbles", [(1900, -300, 0), (2400, -300, 0), (2400, 300, 0), (1900, 300, 0)],
           [(0, 0), (500, 0), (500, 600), (0, 600)])

    def courses(lo, hi, back, front, bottom, rows):
        m.box((back, lo+1.5, bottom+1), (front-5, hi-1.5, bottom+rows*33.333-1), "Stonework", .9)
        for row in range(rows):
            z = bottom+row*100/3
            a = lo
            while a < hi:
                b = min(hi, a+rnd(47, 86))
                if hi-b < 32:
                    b = hi
                m.box((front-18, a+.33, z+.26), (front-rnd(0, 2.15), b-.33, z+33.02),
                      "Limestone", rnd(.6, 1.28), wear=.6)
                if row < 2 and m.rng.random() < .36:
                    moss(m, front-rnd(0, 1), rnd(a+9, b-9), z+.2, 4, rnd(8, 24), 2)
                a = b

    for side in (-1, 1):
        def span(a, b, side=side):
            return (a, b) if side > 0 else (-b, -a)

        # The parapet steps back beside the bridge over the road.
        courses(*span(300, 361), 2000, 2157, 0, 12)
        courses(*span(361, 1800), 2000, 2200, 0, 12)
        courses(*span(400, 1800), 2000, 2200, 400, 3)
        for y in range(400, 1800, 70):
            a, b = span(y, y+70)
            m.box((1998, a+.2, 496), (2203, b-.2, 501), "Slate", .8)

        # The two existing guardians at the end of the walls have a darker
        # window course. Only the north side lies within the art boundary.
        a, b = span(1800, 2300)
        courses(a, b, 1900, 2300, 0, 18)
        m.box((1900, a+6, 600), (2282, b-6, 700), "Split", 1.3)
        for j in range(6):
            y = a+13+94*j
            m.bar((2289, y, 600), (2289, y, 700), 19, 19, 1.1)
        courses(a, b, 1900, 2300, 700, 3)
        for j in range(4):
            a, b = span(1700+j*100, 2400-j*100)
            m.box((max(1900, 1700+j*100), a, 800+j*100), (2400-j*100, b, 900+j*100), "Slate", 3)
        # Chamfered oak at the jamb stays inside the occupied cells.
        y = 333*side
        m.bar((2173, y, 0), (2173, y, 412), 40, 42, 1.4, wear=1)
        for z in (44, 312, 375):
            m.box((2192, y-21, z), (2196, y+21, z+11), "Iron", .42)
            m.bolt((2196, y, z+5), (1, 0, 0), 3.2)
    for x in range(1925, 2300, 50):
        m.bar((x, -400, 420), (x, 400, 420), 49.8, 40, 1.2, wear=.34)
    courses(-400, 400, 1900, 2300, 440, 5)
    return m
