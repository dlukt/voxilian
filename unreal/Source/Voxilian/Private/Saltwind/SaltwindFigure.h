#pragma once

#include "CoreMinimal.h"
#include "GameFramework/Actor.h"
#include "SaltwindFigure.generated.h"

namespace Voxilian::Wire { struct FEntity; }

UCLASS()
class ASaltwindFigure : public AActor
{
    GENERATED_BODY()

public:
    ASaltwindFigure();
    void Dress(const Voxilian::Wire::FEntity& Entity, UMaterialInterface* Plain, uint32 Traveler = 0);
    uint32 TravelerCoat() const { return LiveCoat; }
    void Pose(const Voxilian::Wire::FEntity& Entity);

private:
    uint32 LiveCoat = 0;
    UPROPERTY()
    TObjectPtr<USceneComponent> LeftLeg;
    UPROPERTY()
    TObjectPtr<USceneComponent> RightLeg;
    UPROPERTY()
    TObjectPtr<USceneComponent> LeftArm;
    UPROPERTY()
    TObjectPtr<USceneComponent> RightArm;
};
