#pragma once

#include "CoreMinimal.h"

namespace Voxilian::WorldV1
{
// The wire uses game metres in X,Y,Z order. FIntPoint stores X,Z.
inline constexpr int32 Edge = 16;
inline constexpr int32 CellSize = Edge * 2;
inline constexpr int32 Volume = Edge * Edge * Edge;
inline constexpr int32 FloorY = -1;

struct FPortal
{
    FIntVector Min, Max, Destination;
    bool Contains(FVector Position) const;
};

// Destination only. The server decides whether to transfer an actor.
TOptional<FIntVector> PortalAt(FVector Position);

// Match a server-confirmed discontinuity. A 205 carries no teleport flag.
bool MatchesPortal(FVector Source, FVector Landing);

struct FAddress
{
    FIntPoint Cell;
    uint32 Index;
    int32 Offset;
};

// Cell snapshots sort by X then Z and never cross a district boundary.
inline constexpr int32 Reach = 96 / CellSize;
inline constexpr int32 MaxCells = (2 * Reach + 1) * (2 * Reach + 1);
TArray<FIntPoint> Coverage(FIntPoint Center);
bool ContainsMM(FIntPoint Cell, FIntVector Millimetres);

TOptional<FAddress> Locate(FVector Position);
TOptional<FInt64Vector> ChunkOrigin(FIntPoint Cell, uint32 Index);

// A successful chunk has 4,096 material bytes, X fastest, then Z, then Y.
// An empty array indicates failure. No partially decoded chunk escapes.
TArray<uint8> DecodeChunk(TConstArrayView<uint8> Bytes);
// The immutable v1 layout, with no procedural growth (including seed zero).
TArray<uint8> AuthoredChunk(FIntPoint Cell, uint32 Index);
TArray<uint8> GenerateChunk(FIntPoint Cell, uint32 Index, uint64 Seed);
}
