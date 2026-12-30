#pragma once

#include "CoreMinimal.h"
#include "GameFramework/Actor.h"
#include "NorthGateSite.generated.h"

class AStaticMeshActor;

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

    UPROPERTY(EditInstanceOnly, Category = "North Gate")
    TArray<TObjectPtr<AStaticMeshActor>> Pieces;

    bool HasGeometry() const;
    static const ANorthGateSite* SelectForPlay(UWorld* World, const FString& Revision);
};

namespace Voxilian
{
// Emit the intersection once and up to six disjoint outside slabs. Clipped
// regional ground boxes can extend well past the authored site on both sides.
VOXILIAN_API void SplitAtSite(const ANorthGateSite* Site, FIntVector Min, FIntVector Max,
    TFunctionRef<void(FIntVector, FIntVector, bool)> Emit);
}
