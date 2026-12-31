#pragma once

#include "CoreMinimal.h"
#include "GameFramework/Actor.h"
#include "NorthGateDaylight.generated.h"

class UDirectionalLightComponent;
class UExponentialHeightFogComponent;
class UMaterialInstanceDynamic;
class UMaterialInterface;
class UPointLightComponent;
class USkyAtmosphereComponent;
class USkyLightComponent;
class UVolumetricCloudComponent;

UENUM()
enum class ENorthGateTime : uint8 { Dawn, Midday, Afternoon, Night };

struct FNorthGateLightFrame
{
    float Pitch, Yaw, Kelvin, Lux, Angle;
    float Skylight, SkyLuminance, Mie, Anisotropy, Fog;
    float Bias, Flame, Cloud;
    FLinearColor Tint;
};

// Keep the saved afternoon and manual level edits until a preset is requested.
UCLASS()
class VOXILIAN_API ANorthGateDaylight : public AActor
{
    GENERATED_BODY()

public:
    ANorthGateDaylight();
    virtual void BeginPlay() override;
    virtual void Tick(float DeltaSeconds) override;

    UFUNCTION(BlueprintCallable, CallInEditor, Category = "Daylight")
    void Dawn();

    UFUNCTION(BlueprintCallable, CallInEditor, Category = "Daylight")
    void Midday();

    UFUNCTION(BlueprintCallable, CallInEditor, Category = "Daylight")
    void Afternoon();

    UFUNCTION(BlueprintCallable, CallInEditor, Category = "Daylight")
    void Night();

    UFUNCTION(BlueprintCallable, CallInEditor, Category = "Daylight")
    void AfterRain();

    UFUNCTION(BlueprintCallable, CallInEditor, Category = "Daylight")
    void Overcast();

    void Toggle();
    void AdvanceTime();
    void ChangeSky();
    float ExposureBias() const { return Current.Bias + ExposureOffset; }
    float Moonlight() const { return FMath::SmoothStep(6700.f, 10200.f, Current.Kelvin); }
    float LampIntensity() const { return Lamps.IsEmpty() ? 0.f : Current.Flame; }
    bool RefreshLighting() const { return bFading || Settle > 0.f; }
    const TCHAR* TimeName() const;

    UPROPERTY(EditInstanceOnly, Category = "Daylight", meta = (ClampMin = "0", ClampMax = "2"))
    float FogScale = 1.f;

    UPROPERTY(EditInstanceOnly, Category = "Daylight", meta = (ClampMin = "-2", ClampMax = "2"))
    float ExposureOffset = 0.f;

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
    ENorthGateTime Time = ENorthGateTime::Afternoon;

    UPROPERTY(VisibleInstanceOnly, Category = "Daylight")
    bool bUsingOvercast = false;

    UPROPERTY(Transient)
    TObjectPtr<UMaterialInstanceDynamic> CloudBlend;

    UPROPERTY(Transient)
    TArray<TObjectPtr<UPointLightComponent>> Lamps;

    UPROPERTY(Transient)
    TArray<TObjectPtr<UMaterialInstanceDynamic>> Panes;

    FNorthGateLightFrame Current{};
    FNorthGateLightFrame Start{};
    float Elapsed = 0.f;
    float Settle = 0.f;
    bool bCycling = false;
    bool bFading = false;

    void Select(ENorthGateTime NewTime, bool bCloudy, bool bFade = false);
    void Apply();
    void MountLamps();
    void SetFlame();
};
