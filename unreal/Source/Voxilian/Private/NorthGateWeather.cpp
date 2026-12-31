#include "NorthGateWeather.h"

#include "NorthGateDaylight.h"
#include "NorthGateSite.h"
#include "Components/InstancedStaticMeshComponent.h"
#include "Engine/StaticMeshActor.h"
#include "Engine/Texture2D.h"
#include "Engine/World.h"
#include "EngineUtils.h"
#include "GameFramework/PlayerController.h"
#include "Materials/MaterialInstanceDynamic.h"
#include "Misc/CommandLine.h"
#include "ProceduralMeshComponent.h"

DEFINE_LOG_CATEGORY_STATIC(LogNorthGateWeather, Log, All);

namespace
{
UMaterialInterface* WeatherMaterial(const TCHAR* Name)
{
    const FString Path = FString::Printf(TEXT("/Game/Weather/M_NG_%s.M_NG_%s"), Name, Name);
    return LoadObject<UMaterialInterface>(nullptr, *Path);
}

void BuildShower(UProceduralMeshComponent& Mesh)
{
    // One static batch. The vertex shader uses a shared seed per streak to
    // wrap it around the eye in world space, outside the visible radius.
    constexpr int32 Count = 10400;
    TArray<FVector> Vertices;
    TArray<int32> Indices;
    TArray<FVector2D> Corners, Locations, Flights, Seeds;
    Vertices.Reserve(4 * Count);
    Indices.Reserve(6 * Count);
    for (auto* UV : {&Corners, &Locations, &Flights, &Seeds}) { UV->Reserve(4 * Count); }
    FRandomStream Random(45171);
    for (int32 I = 0; I < Count; ++I)
    {
        const FVector2D Place{Random.FRand(), Random.FRand()};
        // Never derive speed from height. Faster drops would catch up into
        // a single sheet. Integer turns keep the 256 s wrap continuous.
        const FVector2D Flight{Random.FRand(), double(Random.RandRange(146, 196))};
        const FVector2D Seed{Random.FRand(), Random.FRand()};
        const FVector Centre((Place.X - .5) * 4400., (Place.Y - .5) * 4400., Flight.X * 1400.);
        const int32 V = Vertices.Num();
        for (const FVector2D UV : {FVector2D(0, 0), FVector2D(1, 0), FVector2D(1, 1), FVector2D(0, 1)})
        {
            Vertices.Add(Centre + FVector(0., .2 * (UV.X - .5), 12. * (UV.Y - .5)));
            Corners.Add(UV);
            Locations.Add(Place);
            Flights.Add(Flight);
            Seeds.Add(Seed);
        }
        Indices.Append({V, V+1, V+2, V, V+2, V+3});
    }
    Mesh.SetBoundsScale(1.2f);
    Mesh.CreateMeshSection(0, Vertices, Indices, {}, Corners, Locations, Flights, Seeds, {}, {}, false);
}

void BindCover(UMaterialInstanceDynamic* Material, UTexture2D* Map, FLinearColor Grid)
{
    Material->SetTextureParameterValue(TEXT("SkyCover"), Map);
    Material->SetVectorParameterValue(TEXT("Grid"), Grid);
}

// Root-to-tip height, bend and flutter in cm. All materials on the same
// plant share the same stem, including both slots on a mature tree.
FLinearColor PlantMotion(FName Group)
{
    if (Group == TEXT("SM_NG_Hazel")) { return {165, 9, 1, 0}; }
    if (Group == TEXT("SM_NG_Sapling")) { return {460, 12, 1.2f, 0}; }
    if (Group.ToString().StartsWith(TEXT("SM_NG_Fern"))) { return {38, 3, 1, 0}; }
    if (Group.ToString().StartsWith(TEXT("SM_NG_Tuft"))) { return {24, 2.1f, .8f, 0}; }
    return {1000, 14, 1.3f, 0};
}
}

ANorthGateWeather::ANorthGateWeather()
{
    PrimaryActorTick.bCanEverTick = true;
    PrimaryActorTick.TickGroup = TG_PostPhysics;
    Shower = CreateDefaultSubobject<UProceduralMeshComponent>(TEXT("Shower"));
    SetRootComponent(Shower);
    Shower->SetCollisionEnabled(ECollisionEnabled::NoCollision);
    Shower->SetCanEverAffectNavigation(false);
    Shower->SetCastShadow(false);
    Shower->bVisibleInReflectionCaptures = false;
    Shower->bVisibleInRealTimeSkyCaptures = false;
    Shower->SetVisibility(false);
}

void ANorthGateWeather::Configure(const Voxilian::FNorthGateWorld& World, const ANorthGateSite* Site)
{
    FString Preset = TEXT("AfterRain");
    if (!GIsEditor) { FParse::Value(FCommandLine::Get(), TEXT("NorthGateWeather="), Preset); }
    if (!Rain.Start(Preset))
    {
        UE_LOG(LogNorthGateWeather, Warning, TEXT("Unknown weather '%s', using AfterRain."), *Preset);
        Preset = TEXT("AfterRain");
        Rain.Start(Preset);
    }
    TActorIterator<ANorthGateDaylight> Rig(GetWorld());
    Daylight = Rig ? *Rig : nullptr;
    const Voxilian::FNorthGateCover Cover(World);
    const auto& Rect = Cover.Extent;
    const FLinearColor Grid(-Rect.Min.X, -Rect.Min.Y, 1.f / Rect.Width(), 1.f / Rect.Height());
    SkyCover = UTexture2D::CreateTransient(Rect.Width(), Rect.Height(), PF_B8G8R8A8, NAME_None,
        {reinterpret_cast<const uint8*>(Cover.Pixels.GetData()), int64(Cover.Pixels.Num()) * sizeof(FColor)});
    SkyCover->Filter = TF_Nearest;
    SkyCover->SRGB = false;
    SkyCover->NeverStream = true;
    SkyCover->AddressX = TA_Clamp;
    SkyCover->AddressY = TA_Clamp;
    SkyCover->UpdateResource();
    if (Site)
    {
        RestX = -100.f * (Site->RestNorth + 4);
        SetMaterials(*Site, Grid);
    }
    if (auto* Material = WeatherMaterial(TEXT("Shower")))
    {
        Drops = UMaterialInstanceDynamic::Create(Material, this);
        BindCover(Drops, SkyCover, Grid);
        Shower->SetMaterial(0, Drops);
        BuildShower(*Shower);
        Animated.Add(Drops);
#if UE_BUILD_DEVELOPMENT
        if (!GIsEditor && FParse::Param(FCommandLine::Get(), TEXT("NorthGateNoStreaks")))
        {
            // Keep the same wind, wetness, cover and clock in both passes.
            Shower->SetHiddenInGame(true);
            UE_LOG(LogNorthGateWeather, Display, TEXT("Hidden rain streaks."));
        }
#endif
    }
    UpdateWeather();
    UE_LOG(LogNorthGateWeather, Display, TEXT("North Gate weather: %s (%d animated, %d surfaces, %d x %d cover)."),
        *Preset, Animated.Num(), Surfaces.Num(), Rect.Width(), Rect.Height());
}

void ANorthGateWeather::SetMaterials(const ANorthGateSite& Site, FLinearColor Grid)
{
    // Share each override across the kit. Wind also depends on plant size.
    TMap<TPair<UMaterialInterface*, FName>, UMaterialInstanceDynamic*> Used;
    auto Apply = [&](UStaticMeshComponent* Component)
    {
        bool bPlant = false;
        for (int32 I = 0; I < Component->GetNumMaterials(); ++I)
        {
            UMaterialInterface* Source = Component->GetMaterial(I);
            if (!Source) { continue; }
            const FName Name = Source->GetFName();
            const bool bLeaf = Name == TEXT("MI_NG_Broadleaf") || Name == TEXT("MI_NG_Fir") ||
                Name == TEXT("MI_NG_Fern") || Name == TEXT("MI_NG_Tuft");
            const bool bWind = bLeaf || Name == TEXT("MI_SW_Bark");
            const bool bRoad = Name == TEXT("M_NG_Ground") || Name == TEXT("M_NG_Paving");
            const bool bStreet = Name == TEXT("MI_SW_Cobbles") || Name == TEXT("MI_SW_Limestone")
                || Name == TEXT("MI_SW_Soil");
            if (!bWind && !bRoad && !bStreet && Name != TEXT("MI_SW_Copper") && Name != TEXT("MI_SW_Slate")
                && Name != TEXT("MI_SW_Moss") && Name != TEXT("MI_SW_Boulder")) { continue; }

            const FName Plant = bWind ? Component->GetFName() : NAME_None;
            auto& MID = Used.FindOrAdd({Source, Plant});
            if (!MID)
            {
                UMaterialInterface* Parent = Source;
                if (bWind) { Parent = WeatherMaterial(bLeaf ? TEXT("Crown") : TEXT("Bough")); }
                if (bRoad) { Parent = WeatherMaterial(Name == TEXT("M_NG_Ground") ? TEXT("WetGround") : TEXT("WetPaving")); }
                if (bStreet) { Parent = WeatherMaterial(TEXT("Outside")); }
                if (!Parent) { continue; }
                MID = UMaterialInstanceDynamic::Create(Parent, this);
                if (Parent != Source) { MID->CopyInterpParameters(Cast<UMaterialInstance>(Source)); }
                if (bWind) { MID->SetVectorParameterValue(TEXT("Plant"), PlantMotion(Plant)); }
                if (bStreet || bRoad) { BindCover(MID, SkyCover, Grid); }
                if (bWind || bRoad) { Animated.Add(MID); }
                if (!bLeaf && !bRoad)
                {
                    // Retain the kit's relative absorption at the .9 damp reference.
                    Surfaces.Add(MID, MID->K2_GetScalarParameterValue(TEXT("Wetness")) / .9f);
                }
            }
            Component->SetMaterial(I, MID);
            if (bWind)
            {
                bPlant = true;
                Component->SetEvaluateWorldPositionOffset(true);
            }
        }
        return bPlant;
    };
    bool bHidePlants = false;
#if UE_BUILD_DEVELOPMENT
    bHidePlants = !GIsEditor && FParse::Param(FCommandLine::Get(), TEXT("NorthGateNoFoliage"));
#endif
    int32 Hidden = 0;
    for (UInstancedStaticMeshComponent* Group : Site.Woodland)
    {
        if (!IsValid(Group)) { continue; }
        // These are custom instance groups. foliage.DensityScale misses
        // them. Leave rocks, paving and the v1 collision grid alone.
        const bool bPlant = Apply(Group);
        if (bHidePlants && bPlant)
        {
            Group->SetHiddenInGame(true);
            Hidden += Group->GetInstanceCount();
        }
    }
    if (bHidePlants) { UE_LOG(LogNorthGateWeather, Display, TEXT("Hidden plant instances: %d."), Hidden); }
    for (AStaticMeshActor* Piece : Site.Pieces)
    {
        if (IsValid(Piece)) { Apply(Piece->GetStaticMeshComponent()); }
    }
}

void ANorthGateWeather::Toggle()
{
    Rain.Toggle();
    UE_LOG(LogNorthGateWeather, Display, TEXT("Weather change: %s."), Rain.Name());
}

void ANorthGateWeather::Tick(float DeltaSeconds)
{
    Super::Tick(DeltaSeconds);
    Rain.Advance(DeltaSeconds);
    UpdateWeather();
}

void ANorthGateWeather::UpdateWeather()
{
    const auto& Water = Rain.Water();
    const FLinearColor Storm(Rain.Phase(), Water.Drops, Water.Wet, Water.Pools);
    for (UMaterialInstanceDynamic* Material : Animated) { Material->SetVectorParameterValue(TEXT("Storm"), Storm); }
    for (const auto& Pair : Surfaces)
    {
        Pair.Key->SetScalarParameterValue(TEXT("Wetness"), Pair.Value * Water.Wet);
    }
    if (!Drops) { return; }
    Shower->SetVisibility(Water.Drops > 0.f);
    if (!Shower->GetVisibleFlag()) { return; }
    if (Daylight.IsValid())
    {
        const FLinearColor Light(Daylight->Moonlight(), RestX, Daylight->LampIntensity(), 0.f);
        Drops->SetVectorParameterValue(TEXT("Light"), Light);
    }
    // Move the conservative culling bounds only when crossing a grid line.
    const APlayerController* PC = GetWorld()->GetFirstPlayerController();
    if (PC && PC->GetPawn())
    {
        const FVector Point = PC->GetPawn()->GetActorLocation();
        const FVector Centre(FMath::GridSnap(Point.X, 400.), FMath::GridSnap(Point.Y, 400.), 0.);
        if (GetActorLocation() != Centre) { SetActorLocation(Centre); }
    }
}
