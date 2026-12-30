#pragma once

#include "CoreMinimal.h"
#include "GameFramework/Actor.h"
#include "NorthGateDaylight.generated.h"

class UDirectionalLightComponent;
class UExponentialHeightFogComponent;
class UMaterialInterface;
class USkyAtmosphereComponent;
class USkyLightComponent;
class UVolumetricCloudComponent;

// Two still skies at the same solar angle. Leave component edits alone
// when opening the map or entering PIE unless a preset is requested.
UCLASS()
class VOXILIAN_API ANorthGateDaylight : public AActor
{
    GENERATED_BODY()

public:
    ANorthGateDaylight();
    virtual void BeginPlay() override;

    UFUNCTION(BlueprintCallable, CallInEditor, Category = "Daylight")
    void AfterRain();

    UFUNCTION(BlueprintCallable, CallInEditor, Category = "Daylight")
    void Overcast();

    void Toggle();

    UPROPERTY(VisibleAnywhere, Category = "Daylight")
    TObjectPtr<UDirectionalLightComponent> Sun;

    UPROPERTY(VisibleAnywhere, Category = "Daylight")
    TObjectPtr<USkyLightComponent> Sky;

    UPROPERTY(VisibleAnywhere, Category = "Daylight")
    TObjectPtr<USkyAtmosphereComponent> Atmosphere;

    UPROPERTY(VisibleAnywhere, Category = "Daylight")
    TObjectPtr<UExponentialHeightFogComponent> Haze;

    UPROPERTY(VisibleAnywhere, Category = "Daylight")
    TObjectPtr<UVolumetricCloudComponent> Clouds;

    UPROPERTY(EditInstanceOnly, Category = "Daylight")
    TObjectPtr<UMaterialInterface> BrokenCloud;

    UPROPERTY(EditInstanceOnly, Category = "Daylight")
    TObjectPtr<UMaterialInterface> LowCloud;

private:
    UPROPERTY(VisibleInstanceOnly, Category = "Daylight")
    bool bUsingOvercast = false;

    void Apply(bool bCloudy);
};
