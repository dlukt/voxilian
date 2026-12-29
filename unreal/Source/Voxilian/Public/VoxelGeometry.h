#pragma once

#include "CoreMinimal.h"

class AActor;
class UMaterialInterface;
class UStaticMesh;

namespace Voxilian
{
// Server coordinates are metres, X east, -Z north, Y up. In Unreal the
// north-facing player looks down +X, with +Y to the right.
inline FVector ToUnreal(FVector P) { return FVector(-P.Z, P.X, P.Y) * 100.; }
inline FVector FromUnreal(FVector P) { return FVector(P.Y, P.Z, -P.X) / 100.; }

VOXILIAN_API FTransform BoxTransform(FIntVector Min, FIntVector Max, double TopOffset = 0.);
VOXILIAN_API FLinearColor Palette(int32 Material);
VOXILIAN_API void AddWorldRoot(AActor* Actor);
VOXILIAN_API void AddBoxInstances(AActor* Actor, UStaticMesh* Cube, UMaterialInterface* Plain, int32 Id,
    const TArray<FTransform>& Instances, UMaterialInterface* Material = nullptr);
}
