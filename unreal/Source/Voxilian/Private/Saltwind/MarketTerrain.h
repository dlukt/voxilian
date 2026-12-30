#pragma once

#include "CoreMinimal.h"

class AActor;
class UMaterialInterface;
class UProceduralMeshComponent;
namespace Voxilian::Client
{
struct FWorldState;

// Build the visible skin of the published chunks. Collision and the
// authority for material queries stay with the session.
class FMarketTerrain
{
public:
    void Sync(AActor& Actor, const FWorldState& World, UMaterialInterface* Plain);

private:
    struct FPatch
    {
        TWeakObjectPtr<UProceduralMeshComponent> Mesh, Shadow;
        uint64 Mask = 0;
    };
    void Build(FPatch& Patch, AActor& Actor, const FWorldState& World, FIntPoint Cell,
        UMaterialInterface* Plain, TArrayView<UMaterialInterface*> Finishes);
    TMap<FIntPoint, FPatch> Patches;
    TOptional<uint32> Revision;
};
}
