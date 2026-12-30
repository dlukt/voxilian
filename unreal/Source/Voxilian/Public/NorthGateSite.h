#pragma once

#include "CoreMinimal.h"
#include "GameFramework/Actor.h"
#include "NorthGateSite.generated.h"

class AStaticMeshActor;
class UInstancedStaticMeshComponent;
class UMaterialInterface;
class UStaticMesh;

// One authored patch in the North Gate level. The boxes remain authoritative
// for movement. This actor records only which part of their drawing it replaces.
UCLASS()
class VOXILIAN_API ANorthGateSite : public AActor
{
    GENERATED_BODY()

public:
    ANorthGateSite();

    // Half-open world v1 metres, in the same axes as the compiled snapshot.
    UPROPERTY(EditInstanceOnly, Category = "North Gate")
    FIntVector SiteMin = FIntVector::ZeroValue;

    UPROPERTY(EditInstanceOnly, Category = "North Gate")
    FIntVector SiteMax = FIntVector::ZeroValue;

    UPROPERTY(EditInstanceOnly, Category = "North Gate")
    FString SnapshotHash;

    // The local draft file and the position used at the last successful fit.
    UPROPERTY(EditInstanceOnly, Category = "North Gate")
    FString AppliedDraftHash;

    UPROPERTY(EditInstanceOnly, Category = "North Gate")
    int32 RestNorth = -57;

    UPROPERTY(EditInstanceOnly, Category = "North Gate")
    TArray<TObjectPtr<AStaticMeshActor>> Pieces;

    // One saved component per mesh, with editable instances in the level.
    UPROPERTY(VisibleInstanceOnly, Category = "North Gate")
    TArray<TObjectPtr<UInstancedStaticMeshComponent>> Woodland;

#if WITH_EDITORONLY_DATA
    // Previous seed, exclusions and pruned slots. The game only needs the ISMs.
    UPROPERTY(VisibleInstanceOnly, AdvancedDisplay, Category = "North Gate")
    FString WoodlandRecipe;
#endif

#if WITH_EDITOR
    UFUNCTION(BlueprintCallable, Category = "North Gate")
    void RecordWoodlandRecipe(const FString& Recipe);

    UFUNCTION(BlueprintCallable, Category = "North Gate")
    bool PlantGroup(UStaticMesh* Mesh, const TArray<FTransform>& Poses, int32 CullDistance);

    // Each recessed lantern faces west into its room. Save its light on
    // the site so hiding the site also removes the light from the greybox.
    UFUNCTION(BlueprintCallable, Category = "North Gate")
    bool MountLantern(FName Name, FVector Location, float Lumens, float Radius);

    // Let the decal travel with its cut stone, including in the editor.
    UFUNCTION(BlueprintCallable, Category = "North Gate")
    bool InlayShell(AStaticMeshActor* Stone, UMaterialInterface* Mineral);
#endif

    bool HasGeometry() const;
    static const ANorthGateSite* SelectForPlay(UWorld* World, const FString& Revision, bool bForceGreybox);
};

namespace Voxilian
{
// Emit the intersection once and up to six disjoint outside slabs. Clipped
// regional ground boxes can extend well past the authored site on both sides.
VOXILIAN_API void SplitAtSite(const ANorthGateSite* Site, FIntVector Min, FIntVector Max,
    TFunctionRef<void(FIntVector, FIntVector, bool)> Emit);
}
