#include "WorldV1.h"

namespace Voxilian::WorldV1
{
namespace
{
struct FArea
{
    int16 X0, Z0, X1, Z1;
};

struct FBrush
{
    int16 X0, Y0, Z0, X1, Y1, Z1;
    uint8 Material;
};

#include "AtlasV1.inl"

constexpr int32 Layer = Edge * Edge;
constexpr int32 Tile = 8;

TArray<uint8> Authored(int32 X, int32 Z)
{
    TArray<uint8> Voxels;
    Voxels.SetNumZeroed(Volume);
    FMemory::Memset(Voxels.GetData(), Grass, Layer);
    for (const FBrush& B : Brushes)
    {
        const int32 Left = FMath::Max(0, B.X0 - X);
        const int32 Right = FMath::Min(Edge, B.X1 - X);
        const int32 Top = FMath::Max(0, B.Z0 - Z);
        const int32 Bottom = FMath::Min(Edge, B.Z1 - Z);
        if (Left >= Right || Top >= Bottom) { continue; }
        for (int32 Y = B.Y0; Y < B.Y1; ++Y)
        {
            for (int32 Row = Top; Row < Bottom; ++Row)
            {
                const int32 Start = Left + Row * Edge + (Y - FloorY) * Layer;
                FMemory::Memset(Voxels.GetData() + Start, B.Material, Right - Left);
            }
        }
    }
    return Voxels;
}

bool CanGrow(TConstArrayView<uint8> Voxels, int32 Start, int32 X, int32 Z)
{
    for (const FArea& Area : Reserved)
    {
        if (Area.X0 < X + Tile && Area.X1 > X && Area.Z0 < Z + Tile && Area.Z1 > Z) { return false; }
    }
    for (int32 Row = 0; Row < Tile; ++Row)
    {
        for (int32 Column = 0; Column < Tile; ++Column)
        {
            const int32 At = Start + Row * Edge + Column;
            if (Voxels[At] != Grass) { return false; }
            for (int32 H = 1; H < Edge; ++H)
            {
                if (Voxels[At + H * Layer] != 0) { return false; }
            }
        }
    }
    return true;
}

// The v1 roll wraps after each unsigned 32-bit multiplication. Signed
// global tile coordinates contribute their low 32 bits to the roll.
uint32 Mix(uint32 X)
{
    for (int32 Pass = 0; Pass < 2; ++Pass) { X = (X ^ (X >> 16)) * 0x045d9f3bu; }
    return X ^ (X >> 16);
}

void Grow(TArrayView<uint8> Voxels, int32 Start, uint32 Roll, uint8 Accent)
{
    const int32 Center = Start + 3 + int32((Roll >> 3) & 1) + Edge * (3 + int32((Roll >> 4) & 1));
    const int32 Height = 4 + int32((Roll >> 5) & 3);
    const auto Paint = [&](int32 Low, int32 High, int32 Base, int32 End, uint8 Material, bool Round = false)
    {
        for (int32 Z = Low; Z <= High; ++Z)
        {
            for (int32 X = Low; X <= High; ++X)
            {
                if (Round && (X == Low || X == High) && (Z == Low || Z == High)) { continue; }
                for (int32 Y = Base; Y < End; ++Y)
                {
                    Voxels[Center + X + Z * Edge + (Y - FloorY) * Layer] = Material;
                }
            }
        }
    };
    Paint(-2, 2, -1, 0, Accent, true);
    switch (Roll & 7)
    {
    case 3:
    case 4:
        Paint(-2, 2, Height - 2, Height, Leaves, true);
        Paint(-1, 1, Height, Height + 2, Leaves);
        Paint(0, 0, 0, Height, Timber);
        break;
    case 5:
        Paint(-1, 1, 0, 1, Slate);
        Paint(0, 0, 1, Height, Limestone);
        Paint(0, 0, Height, Height + 1, Copper);
        break;
    case 6:
        Paint(-1, 1, 0, 2, Stone);
        Paint(0, 1, 2, Height - 1, Stone);
        break;
    case 7:
        Paint(-1, 1, -1, 1, Water);
        break;
    }
}
}

TArray<FIntPoint> Coverage(FIntPoint Center)
{
    TArray<FIntPoint> Cells;
    if (Center.X < MIN_int32 + Reach || Center.Y < MIN_int32 + Reach
        || Center.X > MAX_int32 - Reach || Center.Y > MAX_int32 - Reach) { return Cells; }
    const auto District = [](FIntPoint P)
    {
        for (const FArea& D : Districts)
        {
            if (P.X >= D.X0 && P.X < D.X1 && P.Y >= D.Z0 && P.Y < D.Z1) { return &D; }
        }
        return static_cast<const FArea*>(nullptr);
    };
    const FArea* Home = District(Center);
    for (int32 X = -Reach; X <= Reach; ++X)
    {
        for (int32 Z = -Reach; Z <= Reach; ++Z)
        {
            const FIntPoint P(Center.X + X, Center.Y + Z);
            if (Home == District(P)) { Cells.Add(P); }
        }
    }
    return Cells;
}

bool ContainsMM(FIntPoint Cell, FIntVector Millimetres)
{
    // The server assigns a cell before rounding the position to millimetres.
    // The high face can therefore appear in this cell or the next one.
    constexpr int64 Side = CellSize * 1000;
    const int64 X = int64(Millimetres.X) - Cell.X * Side;
    const int64 Z = int64(Millimetres.Z) - Cell.Y * Side;
    return X >= 0 && X <= Side && Z >= 0 && Z <= Side;
}

TOptional<FIntVector> PortalAt(FVector Position)
{
    for (const FPortal& Portal : Portals)
    {
        if (Portal.Contains(Position)) { return Portal.Destination; }
    }
    return {};
}

bool MatchesPortal(FVector Source, FVector Landing)
{
    // Allow a few coalesced movement updates on either side of the
    // crossing. A long jump elsewhere is still a correction.
    constexpr double Margin = 3.;
    for (const FPortal& Portal : Portals)
    {
        const FBox Mouth(FVector(Portal.Min), FVector(Portal.Max));
        if (Mouth.ComputeSquaredDistanceToPoint(Source) <= Margin * Margin
            && FVector::DistSquared(Landing, FVector(Portal.Destination)) <= Margin * Margin)
        {
            return true;
        }
    }
    return false;
}

static TArray<uint8> MakeV1Chunk(FIntPoint Cell, uint32 Index, TOptional<uint64> Seed)
{
    const auto Corner = ChunkOrigin(Cell, Index);
    if (!Corner) { return {}; }
    if (Corner->X < Bounds.X0 || Corner->X >= Bounds.X1 || Corner->Z < Bounds.Z0 || Corner->Z >= Bounds.Z1)
    {
        // A valid view can extend past the atlas. Match the server's solid exterior.
        TArray<uint8> Exterior;
        Exterior.Init(Stone, Volume);
        return Exterior;
    }

    const int32 X = int32(Corner->X), Z = int32(Corner->Z);
    TArray<uint8> Voxels = Authored(X, Z);
    if (!Seed) { return Voxels; }
    const uint32 Base = Mix(Mix(uint32(*Seed) ^ 0x9e3779b9u) ^ uint32(*Seed >> 32));
    const auto Draw = [Base](int32 A, int32 B, uint32 Salt)
    {
        return Mix(Mix(Base ^ Salt ^ uint32(A)) ^ uint32(B));
    };
    constexpr uint8 Accents[] = {Moss, Soil, Gravel, Sand};
    const uint8 Accent = Accents[Draw(Cell.X, Cell.Y, 0x243f6a88u) & 3];
    for (int32 Row = 0; Row < Edge; Row += Tile)
    {
        for (int32 Column = 0; Column < Edge; Column += Tile)
        {
            const int32 At = Column + Edge * Row;
            if (CanGrow(Voxels, At, X + Column, Z + Row))
            {
                Grow(Voxels, At, Draw(X + Column, Z + Row, 0), Accent);
            }
        }
    }
    return Voxels;
}

TArray<uint8> AuthoredChunk(FIntPoint Cell, uint32 Index)
{
    return MakeV1Chunk(Cell, Index, {});
}

TArray<uint8> GenerateChunk(FIntPoint Cell, uint32 Index, uint64 Seed)
{
    return MakeV1Chunk(Cell, Index, Seed);
}
}
