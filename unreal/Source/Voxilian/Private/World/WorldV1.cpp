#include "WorldV1.h"

namespace Voxilian::WorldV1
{
bool FPortal::Contains(FVector Position) const
{
    return Position.X >= Min.X && Position.X < Max.X
        && Position.Y >= Min.Y && Position.Y < Max.Y
        && Position.Z >= Min.Z && Position.Z < Max.Z;
}

TOptional<FAddress> Locate(FVector Position)
{
    constexpr double Limit = -double(MIN_int32) * CellSize;
    if (!(Position.X >= -Limit && Position.X < Limit && Position.Z >= -Limit && Position.Z < Limit
        && Position.Y >= FloorY && Position.Y < FloorY + Edge)) { return {}; }

    // Floor in metres first, even immediately west of a negative boundary.
    // C++20 arithmetic right shifts round towards minus infinity.
    const int64 X = FMath::FloorToInt64(Position.X);
    const int64 Z = FMath::FloorToInt64(Position.Z);
    const FIntPoint Cell(int32(X >> 5), int32(Z >> 5));
    const uint32 Index = uint32((X & Edge) != 0) + 2u * uint32((Z & Edge) != 0);
    const int32 Offset = int32(X & 15) + Edge * int32(Z & 15) + Edge * Edge * (FMath::FloorToInt(Position.Y) - FloorY);
    return FAddress{Cell, Index, Offset};
}

TOptional<FInt64Vector> ChunkOrigin(FIntPoint Cell, uint32 Index)
{
    if (Index >= 4) { return {}; }
    return FInt64Vector(int64(Cell.X) * CellSize + (Index & 1) * Edge, FloorY,
        int64(Cell.Y) * CellSize + (Index >> 1) * Edge);
}

TArray<uint8> DecodeChunk(TConstArrayView<uint8> Bytes)
{
    if (Bytes.Num() < 4 || Bytes.Num() > 1 + 3 * Volume || (Bytes.Num() - 1) % 3 || Bytes[0] != 1) { return {}; }

    TArray<uint8> Materials;
    Materials.SetNumUninitialized(Volume);
    int32 At = 0;
    for (int32 I = 1; I < Bytes.Num(); I += 3)
    {
        const int32 Count = Bytes[I] | (Bytes[I + 1] << 8);
        const uint8 Material = Bytes[I + 2];
        if (!Count || Count > Volume - At || Material >= 32 || (I > 1 && Material == Bytes[I - 1])) { return {}; }
        FMemory::Memset(Materials.GetData() + At, Material, Count);
        At += Count;
    }
    if (At != Volume) { return {}; }
    return Materials;
}
}
