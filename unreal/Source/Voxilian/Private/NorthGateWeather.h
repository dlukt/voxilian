#pragma once

#include "CoreMinimal.h"
#include "GameFramework/Actor.h"
#include "NorthGateRain.h"
#include "NorthGateWeather.generated.h"

class ANorthGateDaylight;
class ANorthGateSite;
class UMaterialInstanceDynamic;
class UProceduralMeshComponent;
class UTexture2D;

// Runtime only. Never change the saved study materials or the movement grid.
UCLASS(NotPlaceable, Transient)
class ANorthGateWeather : public AActor
{
    GENERATED_BODY()

public:
    ANorthGateWeather();
    void Configure(const Voxilian::FNorthGateWorld& World, const ANorthGateSite* Site);
    virtual void Tick(float DeltaSeconds) override;
    void Toggle();
    const TCHAR* WeatherName() const { return Rain.Name(); }

private:
    Voxilian::FNorthGateRain Rain;
    TWeakObjectPtr<ANorthGateDaylight> Daylight;

    UPROPERTY(Transient)
    TObjectPtr<UProceduralMeshComponent> Shower;
    UPROPERTY(Transient)
    TObjectPtr<UTexture2D> SkyCover;
    UPROPERTY(Transient)
    TObjectPtr<UMaterialInstanceDynamic> Drops;
    UPROPERTY(Transient)
    TArray<TObjectPtr<UMaterialInstanceDynamic>> Animated;
    UPROPERTY(Transient)
    TMap<TObjectPtr<UMaterialInstanceDynamic>, float> Surfaces;

    float RestX = 0.f;

    void SetMaterials(const ANorthGateSite& Site, FLinearColor Grid);
    void UpdateWeather();
};
