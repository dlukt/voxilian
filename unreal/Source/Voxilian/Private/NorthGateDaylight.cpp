#include "NorthGateDaylight.h"

#include "NorthGateSite.h"
#include "Components/DirectionalLightComponent.h"
#include "Components/PointLightComponent.h"
#include "Components/StaticMeshComponent.h"
#include "Components/ExponentialHeightFogComponent.h"
#include "Components/SkyAtmosphereComponent.h"
#include "Components/SkyLightComponent.h"
#include "Components/VolumetricCloudComponent.h"
#include "Engine/StaticMesh.h"
#include "Engine/StaticMeshActor.h"
#include "Engine/World.h"
#include "EngineUtils.h"
#include "Materials/MaterialInstanceDynamic.h"
#include "Materials/MaterialInterface.h"
#include "Misc/CommandLine.h"

DEFINE_LOG_CATEGORY_STATIC(LogNorthGateDaylight, Log, All);

namespace
{
using ETime = ENorthGateTime;
using FLightFrame = FNorthGateLightFrame;
constexpr float FadeSeconds = 6.f;
constexpr float HoldSeconds = 2.f;

FLightFrame Preset(ETime Time, bool bCloudy)
{
    // One source casts the primary shadows throughout the pass. Cloud pairs
    // share an angle so L alone never shifts the shadows across the path.
    switch (Time)
    {
    case ETime::Dawn:
        if (bCloudy) { return {-9, -64, 5100, 1.8, 12, 9, 6, .067, .53, .082, .25, .16, 1, {1, .88, .81}}; }
        return {-9, -64, 3900, 6, 2.4, 6.7, 4.7, .031, .69, .067, .25, .16, 0, {1, .86, .82}};
    case ETime::Midday:
        if (bCloudy) { return {-54, 4, 6800, 4.1, 15, 8, 5.2, .046, .5, .042, -.5, 0, 1, {1, .99, .91}}; }
        return {-54, 4, 5980, 14, 1.45, 5.4, 2.7, .009, .65, .025, -.5, 0, 0, {1, .96, .91}};
    case ETime::Night:
        if (bCloudy) { return {-39, 151, 10900, .33, 8, 21, 4, .048, .46, .056, 1.4, 1, 1, {.68, .84, 1}}; }
        return {-39, 151, 10200, .51, 1.4, 16, 2.4, .012, .6, .04, 1.4, 1, 0, {.71, .86, 1}};
    default:
        if (bCloudy) { return {-20.75, 61.5, 6650, 3.25, 14, 9.25, 6.5, .052, .5, .056, 0, 0, 1, {1, .99, .89}}; }
        return {-20.75, 61.5, 5630, 11, 2.1, 6.25, 3.2, .011, .68, .038, 0, 0, 0, {1, .93, .88}};
    }
}

FLightFrame Blend(const FLightFrame& A, const FLightFrame& B, float T)
{
    auto Mix = [T](float X, float Y) { return FMath::Lerp(X, Y, T); };
    // The indirect light on a shaded surface follows the sky several frames
    // later. Let the sun change first so the moon exposure cannot brighten
    // the previous afternoon. At dawn let the sky recover before stopping down.
    const float Dusk = FMath::SmoothStep(.75f, 1.f, B.Bias - A.Bias);
    const float Twilight = FMath::SmoothStep(.75f, 1.f, FMath::Abs(B.Bias - A.Bias));
    const float Adapt = T - Twilight * T * (1.f - T);
    // Ease illumination in stops to keep the last part of dusk gradual.
    const float Sun = T + Dusk * T * (1.f - T);
    const float Lux = FMath::Exp2(FMath::Lerp(FMath::Log2(A.Lux), FMath::Log2(B.Lux), Sun));
    return {
        Mix(A.Pitch, B.Pitch), FRotator3f::NormalizeAxis(A.Yaw + T * FMath::FindDeltaAngleDegrees(A.Yaw, B.Yaw)),
        Mix(A.Kelvin, B.Kelvin), Lux, Mix(A.Angle, B.Angle),
        FMath::Lerp(A.Skylight, B.Skylight, Adapt), Mix(A.SkyLuminance, B.SkyLuminance),
        Mix(A.Mie, B.Mie), Mix(A.Anisotropy, B.Anisotropy), Mix(A.Fog, B.Fog),
        FMath::Lerp(A.Bias, B.Bias, Adapt), Mix(A.Flame, B.Flame), Mix(A.Cloud, B.Cloud), FMath::Lerp(A.Tint, B.Tint, T)
    };
}

bool ReadValue(const TCHAR* Key, float Min, float Max, float& Value)
{
    FString Raw;
    if (!FParse::Value(FCommandLine::Get(), Key, Raw)) { return false; }
    float Number;
    if (!Raw.IsNumeric() || !LexTryParseString(Number, *Raw) || !FMath::IsFinite(Number)
        || Number < Min || Number > Max)
    {
        UE_LOG(LogNorthGateDaylight, Warning, TEXT("Use -%s with a number between %g and %g."), Key, Min, Max);
        return false;
    }
    Value = Number;
    return true;
}
}

ANorthGateDaylight::ANorthGateDaylight()
{
    PrimaryActorTick.bCanEverTick = true;
    PrimaryActorTick.bStartWithTickEnabled = false;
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
    MountLamps();
    const TCHAR* Args = FCommandLine::Get();
    bCycling = FParse::Param(Args, TEXT("NorthGateCycle"));
    ETime Requested = bCycling ? ETime::Dawn : Time;
    bool bCloudy = bUsingOvercast;
    bool bApply = bCycling;
    FString Choice;
    if (FParse::Value(Args, TEXT("NorthGateTime="), Choice))
    {
        const int64 Parsed = StaticEnum<ETime>()->GetValueByNameString(Choice);
        if (Parsed >= 0 && Parsed <= static_cast<int64>(ETime::Night))
        {
            Requested = static_cast<ETime>(Parsed);
            bApply = true;
        }
        else { UE_LOG(LogNorthGateDaylight, Warning, TEXT("Use -NorthGateTime=Dawn, Midday, Afternoon or Night.")); }
    }
    if (FParse::Value(Args, TEXT("NorthGateSky="), Choice))
    {
        if (Choice == TEXT("AfterRain") || Choice == TEXT("Overcast"))
        {
            bCloudy = Choice == TEXT("Overcast");
            bApply = true;
        }
        else { UE_LOG(LogNorthGateDaylight, Warning, TEXT("Use -NorthGateSky=AfterRain or -NorthGateSky=Overcast.")); }
    }
    bApply |= ReadValue(TEXT("NorthGateFog="), 0.f, 2.f, FogScale);
    bApply |= ReadValue(TEXT("NorthGateEV="), -2.f, 2.f, ExposureOffset);
    if (bApply) { Select(Requested, bCloudy); }
    else
    {
        Current = Preset(Time, bUsingOvercast);
        SetFlame();
    }
}

const TCHAR* ANorthGateDaylight::TimeName() const
{
    switch (Time)
    {
    case ETime::Dawn: return TEXT("Dawn");
    case ETime::Midday: return TEXT("Midday");
    case ETime::Night: return TEXT("Night");
    default: return TEXT("Afternoon");
    }
}

void ANorthGateDaylight::Dawn() { Select(ETime::Dawn, bUsingOvercast); }
void ANorthGateDaylight::Midday() { Select(ETime::Midday, bUsingOvercast); }
void ANorthGateDaylight::Afternoon() { Select(ETime::Afternoon, bUsingOvercast); }
void ANorthGateDaylight::Night() { Select(ETime::Night, bUsingOvercast); }
void ANorthGateDaylight::AfterRain() { Select(Time, false); }
void ANorthGateDaylight::Overcast() { Select(Time, true); }
void ANorthGateDaylight::Toggle() { Select(Time, !bUsingOvercast); }

void ANorthGateDaylight::AdvanceTime()
{
    Select(Time == ETime::Night ? ETime::Dawn : static_cast<ETime>(static_cast<uint8>(Time) + 1), bUsingOvercast, true);
}

void ANorthGateDaylight::ChangeSky() { Select(Time, !bUsingOvercast, true); }

void ANorthGateDaylight::Select(ETime NewTime, bool bCloudy, bool bFade)
{
#if WITH_EDITOR
    if (GetWorld() && !GetWorld()->IsGameWorld())
    {
        Modify();
        for (USceneComponent* Part : GetRootComponent()->GetAttachChildren()) { Part->Modify(); }
    }
#endif
    Start = Current;
    Time = NewTime;
    bUsingOvercast = bCloudy;
    bFading = bFade;
    Settle = 0.f;
    Elapsed = 0.f;
    if (!bFading)
    {
        Current = Preset(Time, bCloudy);
        Apply();
    }
    SetActorTickEnabled(bCycling || bFading);
    UE_LOG(LogNorthGateDaylight, Display, TEXT("North Gate sky: %s"), bCloudy ? TEXT("Overcast") : TEXT("AfterRain"));
    UE_LOG(LogNorthGateDaylight, Display, TEXT("North Gate time: %s, haze x%.2f, exposure offset %+.2f."),
        TimeName(), FogScale, ExposureOffset);
}

void ANorthGateDaylight::Tick(float Seconds)
{
    Super::Tick(Seconds);
    Elapsed += Seconds;
    if (bCycling && !bFading && Elapsed >= HoldSeconds)
    {
        const float Remainder = Elapsed - HoldSeconds;
        AdvanceTime();
        Elapsed = Remainder;
    }
    if (!bFading)
    {
        Settle = FMath::Max(0.f, Settle - Seconds);
        if (!bCycling && Settle == 0.f) { SetActorTickEnabled(false); }
        return;
    }
    const FLightFrame Target = Preset(Time, bUsingOvercast);
    if (Elapsed >= FadeSeconds)
    {
        Current = Target;
        bFading = false;
        Elapsed -= FadeSeconds;
        Settle = HoldSeconds;
    }
    else { Current = Blend(Start, Target, FMath::SmoothStep(0.f, FadeSeconds, Elapsed)); }
    Apply();
}

void ANorthGateDaylight::Apply()
{
    Sun->SetRelativeRotation(FRotator(Current.Pitch, Current.Yaw, 0.));
    Sun->SetUseTemperature(true);
    Sun->SetTemperature(Current.Kelvin);
    Sun->SetIntensity(Current.Lux);
    Sun->SetLightSourceAngle(Current.Angle);
    Sun->SetIndirectLightingIntensity(1.2f);
    Sky->SetRealTimeCapture(true);
    Sky->SetLightColor(Current.Tint);
    Sky->SetLowerHemisphereColor(FLinearColor(.03f, .0276f, .0234f));
    Sky->SetIntensity(Current.Skylight);
    Atmosphere->SetSkyAndAerialPerspectiveLuminanceFactor(FLinearColor::White * Current.SkyLuminance);
    Atmosphere->SetMieScatteringScale(Current.Mie);
    Atmosphere->SetMieAnisotropy(Current.Anisotropy);
    Haze->SetFogDensity(Current.Fog * FogScale);
    Haze->SetFogHeightFalloff(.12f);
    Haze->SetStartDistance(900.f);
    Haze->SetVolumetricFog(true);
    const float Cloud = Current.Cloud;
    UMaterialInterface* Layer = Cloud >= 1.f ? LowCloud : BrokenCloud;
    if (Cloud > 0.f && Cloud < 1.f && BrokenCloud)
    {
        if (!CloudBlend) { CloudBlend = UMaterialInstanceDynamic::Create(BrokenCloud, this); }
        CloudBlend->SetScalarParameterValue(TEXT("Cloud_GlobalCoverage"), FMath::Lerp(-.13f, .055f, Cloud));
        CloudBlend->SetScalarParameterValue(TEXT("Cloud_GlobalDensity"), FMath::Lerp(.011f, .013f, Cloud));
        CloudBlend->SetScalarParameterValue(TEXT("Layout_CloudGlobalScale"), FMath::Lerp(124.f, 136.f, Cloud));
        Layer = CloudBlend;
    }
    if (Layer && Clouds->GetMaterial() != Layer) { Clouds->SetMaterial(Layer); }
    SetFlame();
}

void ANorthGateDaylight::SetFlame()
{
    for (UPointLightComponent* Lamp : Lamps) { Lamp->SetIntensity(76.f * Current.Flame); }
    for (UMaterialInstanceDynamic* Pane : Panes) { Pane->SetScalarParameterValue(TEXT("Flame"), Current.Flame); }
}

void ANorthGateDaylight::MountLamps()
{
    for (TActorIterator<ANorthGateSite> Site(GetWorld()); Site; ++Site)
    {
        if (Site->IsHidden()) { continue; }
        UStaticMesh* Mesh = LoadObject<UStaticMesh>(nullptr, TEXT("/Game/Weather/SM_SW_RoadLamp.SM_SW_RoadLamp"));
        if (!Mesh) { return; }
        for (AStaticMeshActor* Piece : Site->Pieces)
        {
            // The local joint IDs survive a move of the rest and a fresh site fit.
            if (!IsValid(Piece) || !(Piece->ActorHasTag(TEXT("Saltwind.station.tie.0.-3500.3500"))
                || Piece->ActorHasTag(TEXT("Saltwind.rest.tie.0.-2000.3500")))) { continue; }

            auto* Cage = NewObject<UStaticMeshComponent>(this);
            Cage->SetupAttachment(Piece->GetStaticMeshComponent());
            Cage->SetStaticMesh(Mesh);
            Cage->SetMobility(EComponentMobility::Movable);
            Cage->SetCollisionEnabled(ECollisionEnabled::NoCollision);
            Cage->SetCanEverAffectNavigation(false);
            // The point source sits inside opaque, frosted glass.
            Cage->SetCastShadow(false);
            Cage->RegisterComponent();
            if (auto* Glass = Cage->CreateDynamicMaterialInstance(Cage->GetMaterialIndex(TEXT("Glass"))))
            {
                Panes.Add(Glass);
            }

            auto* Lamp = NewObject<UPointLightComponent>(this);
            Lamp->SetupAttachment(Cage);
            Lamp->SetRelativeLocation(FVector(0, 0, -69));
            Lamp->SetMobility(EComponentMobility::Movable);
            Lamp->SetIntensityUnits(ELightUnits::Lumens);
            Lamp->SetIntensity(0.f);
            Lamp->SetSourceRadius(10.f);
            Lamp->SetAttenuationRadius(1080.f);
            Lamp->SetUseTemperature(true);
            Lamp->SetTemperature(2380.f);
            Lamp->SetCastShadows(true);
            Lamp->RegisterComponent();
            Lamps.Add(Lamp);
        }
    }
}
