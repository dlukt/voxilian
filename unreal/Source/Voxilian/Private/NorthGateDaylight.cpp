#include "NorthGateDaylight.h"

#include "Components/DirectionalLightComponent.h"
#include "Components/ExponentialHeightFogComponent.h"
#include "Components/SkyAtmosphereComponent.h"
#include "Components/SkyLightComponent.h"
#include "Components/VolumetricCloudComponent.h"
#include "Engine/World.h"
#include "Materials/MaterialInterface.h"
#include "Misc/CommandLine.h"

DEFINE_LOG_CATEGORY_STATIC(LogNorthGateDaylight, Log, All);

ANorthGateDaylight::ANorthGateDaylight()
{
    SetRootComponent(CreateDefaultSubobject<USceneComponent>(TEXT("Daylight")));
    Sun = CreateDefaultSubobject<UDirectionalLightComponent>(TEXT("Sun"));
    Sky = CreateDefaultSubobject<USkyLightComponent>(TEXT("Skylight"));
    Atmosphere = CreateDefaultSubobject<USkyAtmosphereComponent>(TEXT("Atmosphere"));
    Haze = CreateDefaultSubobject<UExponentialHeightFogComponent>(TEXT("Coastal haze"));
    Clouds = CreateDefaultSubobject<UVolumetricCloudComponent>(TEXT("Clouds"));
    USceneComponent* Parts[] = {Sun, Sky, Atmosphere, Haze, Clouds};
    for (USceneComponent* Part : Parts)
    {
        Part->SetupAttachment(GetRootComponent());
        Part->SetMobility(EComponentMobility::Movable);
    }
    Haze->SetRelativeLocation(FVector(0, 0, 450));
    Sun->ContactShadowLengthInWS = true;
    Sun->ContactShadowLength = 5.f;
}

void ANorthGateDaylight::BeginPlay()
{
    Super::BeginPlay();
    FString Choice;
    if (FParse::Value(FCommandLine::Get(), TEXT("NorthGateSky="), Choice))
    {
        if (Choice == TEXT("AfterRain")) { AfterRain(); }
        else if (Choice == TEXT("Overcast")) { Overcast(); }
        else { UE_LOG(LogNorthGateDaylight, Warning, TEXT("Use -NorthGateSky=AfterRain or -NorthGateSky=Overcast.")); }
    }
}

void ANorthGateDaylight::AfterRain() { Apply(false); }
void ANorthGateDaylight::Overcast() { Apply(true); }
void ANorthGateDaylight::Toggle() { Apply(!bUsingOvercast); }

void ANorthGateDaylight::Apply(bool bCloudy)
{
#if WITH_EDITOR
    if (GetWorld() && !GetWorld()->IsGameWorld())
    {
        Modify();
        for (USceneComponent* Part : GetRootComponent()->GetAttachChildren()) { Part->Modify(); }
    }
#endif
    bUsingOvercast = bCloudy;
    // Keep the sun in the gap between the tree crowns. Only the angular
    // spread and the light change. Camera exposure stays fixed at EV 0.
    Sun->SetRelativeRotation(FRotator(-20.75, 61.5, 0.));
    Sun->SetUseTemperature(true);
    Sun->SetTemperature(bCloudy ? 6650.f : 5630.f);
    Sun->SetIntensity(bCloudy ? 3.25f : 11.f);
    Sun->SetLightSourceAngle(bCloudy ? 14.f : 2.1f);
    Sun->SetIndirectLightingIntensity(1.2f);

    Sky->SetRealTimeCapture(true);
    Sky->SetLightColor(bCloudy ? FLinearColor(1, .99f, .89f) : FLinearColor(1, .93f, .88f));
    Sky->SetLowerHemisphereColor(FLinearColor(.03f, .0276f, .0234f));
    Sky->SetIntensity(bCloudy ? 9.25f : 6.25f);
    Atmosphere->SetSkyAndAerialPerspectiveLuminanceFactor(FLinearColor::White * (bCloudy ? 6.5f : 3.2f));
    Atmosphere->SetMieScatteringScale(bCloudy ? .052f : .011f);
    Atmosphere->SetMieAnisotropy(bCloudy ? .5f : .68f);
    Haze->SetFogDensity(bCloudy ? .056f : .038f);
    Haze->SetFogHeightFalloff(.12f);
    Haze->SetStartDistance(900.f);
    Haze->SetVolumetricFog(true);
    if (UMaterialInterface* Material = bCloudy ? LowCloud : BrokenCloud)
    {
        Clouds->SetMaterial(Material);
    }
    UE_LOG(LogNorthGateDaylight, Display, TEXT("North Gate sky: %s"), bCloudy ? TEXT("Overcast") : TEXT("AfterRain"));
}
