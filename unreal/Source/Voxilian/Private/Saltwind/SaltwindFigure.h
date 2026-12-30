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
    void Dress(const Voxilian::Wire::FEntity& Entity, UMaterialInterface* Plain);
    void Pose(const Voxilian::Wire::FEntity& Entity);

private:
    UPROPERTY()
    TObjectPtr<USceneComponent> LeftLeg;
    UPROPERTY()
    TObjectPtr<USceneComponent> RightLeg;
    UPROPERTY()
    TObjectPtr<USceneComponent> LeftArm;
    UPROPERTY()
    TObjectPtr<USceneComponent> RightArm;
};
