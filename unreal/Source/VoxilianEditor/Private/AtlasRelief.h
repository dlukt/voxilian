#pragma once

#include "AtlasDocument.h"

class ALandscape;

namespace Voxilian::Relief
{
// 63-quad components. One metre per quad. These edges enclose the entire
// mainland district with space at the edge for the Landscape falloff.
inline constexpr int32 Quads = 63;
inline constexpr int32 North = 9 * Quads;
inline constexpr int32 East = 10 * Quads;
inline constexpr int32 WestEdge = 112 - East / 2;
inline constexpr int32 EastEdge = WestEdge + East;
inline FVector Corner() { return FVector(-North * 50., WestEdge * 100., 0); }

TArray<uint16> Heights(const TArray<FItem>& Items);
bool Initialize(ALandscape& Land);
bool Update(const TArray<FItem>& Items, FString& Status);
}
