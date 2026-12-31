#include "NorthGateGame.h"

#if WITH_DEV_AUTOMATION_TESTS
#include "NorthGateDaylight.h"
#include "NorthGateSite.h"
#include "NorthGateWeather.h"
#include "ProceduralMeshComponent.h"
#include "Engine/Texture2D.h"
#include "VoxelGeometry.h"
#include "Camera/CameraComponent.h"
#include "Components/DecalComponent.h"
#include "Components/DirectionalLightComponent.h"
#include "Components/ExponentialHeightFogComponent.h"
#include "Components/InstancedStaticMeshComponent.h"
#include "Components/PointLightComponent.h"
#include "Components/RectLightComponent.h"
#include "Components/SkyLightComponent.h"
#include "Components/VolumetricCloudComponent.h"
#include "Engine/Engine.h"
#include "Engine/StaticMeshActor.h"
#include "Engine/World.h"
#include "EngineUtils.h"
#include "EnhancedInputComponent.h"
#include "GameFramework/PlayerController.h"
#include "GameFramework/PlayerStart.h"
#include "Materials/Material.h"
#include "Materials/MaterialInterface.h"
#include "Materials/MaterialInstanceDynamic.h"
#include "Misc/AutomationTest.h"
#include "Misc/CommandLine.h"

static UWorld* NorthGateGameWorld()
{
    // Let -game load the configured map and possess a player before the test.
    // Opening the map here would mask a broken GameDefaultMap on a fresh install.
    for (const FWorldContext& Context : GEngine->GetWorldContexts())
    {
        if (Context.WorldType == EWorldType::Game) { return Context.World(); }
    }
    return nullptr;
}

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FNorthGateDaylightTest, "Voxilian.Runtime.NorthGateDaylight",
    EAutomationTestFlags::ClientContext | EAutomationTestFlags::ProductFilter)

bool FNorthGateDaylightTest::RunTest(const FString& Parameters)
{
    UWorld* World = NorthGateGameWorld();
    if (!TestNotNull(TEXT("game world"), World)) { return false; }
    TActorIterator<ANorthGateDaylight> Lights(World);
    if (!TestTrue(TEXT("daylight in playable map"), !!Lights)) { return false; }
    ANorthGateDaylight* Light = *Lights;
    ++Lights;
    TestTrue(TEXT("one rig"), !Lights);
    TestTrue(TEXT("both cloud layers"), Light->BrokenCloud && Light->LowCloud && Light->LowCloud != Light->BrokenCloud);
    TestTrue(TEXT("contact shadows in cm"), Light->Sun->ContactShadowLengthInWS && Light->Sun->ContactShadowLength == 5.f);
    TestTrue(TEXT("dynamic sky"), Light->Sky->bRealTimeCapture && Light->Haze->bEnableVolumetricFog);
    const FRotator Angle(-20.75, 61.5, 0.);
    auto Check = [&](bool bOvercast)
    {
        TestTrue(TEXT("fixed sun"), Light->Sun->GetComponentRotation().Equals(Angle, .01));
        TestEqual(TEXT("direct light"), Light->Sun->Intensity, bOvercast ? 3.25f : 11.f);
        TestEqual(TEXT("sky light"), Light->Sky->Intensity, bOvercast ? 9.25f : 6.25f);
        TestEqual(TEXT("cloud material"), Light->Clouds->GetMaterial(),
            bOvercast ? Light->LowCloud.Get() : Light->BrokenCloud.Get());
    };
    Check(false);
    Light->Toggle();
    Check(true);
    Light->Toggle();
    Check(false);
    return true;
}

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FNorthGateWeatherTest, "Voxilian.Runtime.NorthGateWeather",
    EAutomationTestFlags::ClientContext | EAutomationTestFlags::ProductFilter)

bool FNorthGateWeatherTest::RunTest(const FString& Parameters)
{
    UWorld* World = NorthGateGameWorld();
    if (!TestNotNull(TEXT("game world"), World)) { return false; }
    TActorIterator<ANorthGateWeather> Storm(World);
    TActorIterator<ANorthGateSite> Site(World);
    if (!TestTrue(TEXT("weather on the playable map"), Storm && Site)) { return false; }
    const auto* Mode = World->GetAuthGameMode<ANorthGateGameMode>();
    if (!Mode) { return false; }
    const Voxilian::FNorthGateCover Cover(Mode->GetTerrain());
    for (int32 X = 0; X < 7; ++X)
    {
        for (int32 Z = Site->RestNorth - 1; Z < Site->RestNorth + 9; ++Z)
        {
            TestTrue(TEXT("full span of the fitted rest roof"), Cover.At(X, Z).R >= 4);
        }
    }
    for (int32 X = 3; X < 13; ++X)
    {
        for (int32 Z = -36; Z < -26; ++Z)
        {
            TestTrue(TEXT("full span of the station roof"), Cover.At(X, Z).R >= 4);
        }
    }
    auto* Shower = Storm->FindComponentByClass<UProceduralMeshComponent>();
    if (!TestNotNull(TEXT("shower"), Shower)) { return false; }
    TestFalse(TEXT("rain cannot block the player"), Shower->IsCollisionEnabled());
#if UE_BUILD_DEVELOPMENT
    TestEqual(TEXT("profile can hide just the streaks"), bool(Shower->bHiddenInGame),
        FParse::Param(FCommandLine::Get(), TEXT("NorthGateNoStreaks")));
#endif
    const auto* Section = Shower->GetProcMeshSection(0);
    if (!TestNotNull(TEXT("rain volume"), Section)) { return false; }
    // A speed derived from starting height collapsed the entire shower
    // into the same metre five seconds in. Check the actual per-drop data.
    int32 Layers[14]{};
    const auto& Vertices = Section->ProcVertexBuffer;
    for (int32 I = 0; I < Vertices.Num(); I += 4)
    {
        const FVector2D Flight = Vertices[I].UV2;
        const double Z = Flight.X - Flight.Y * (5. / 256.);
        ++Layers[FMath::FloorToInt(14. * (Z - FMath::FloorToDouble(Z)))];
    }
    const int32 Mean = Vertices.Num() / (4 * 14);
    for (int32 Count : Layers)
    {
        TestTrue(TEXT("drops throughout the air column"), Count > Mean / 2 && Count < Mean * 2);
    }
    auto* Drops = Cast<UMaterialInstanceDynamic>(Shower->GetMaterial(0));
    if (!TestNotNull(TEXT("drop material"), Drops)) { return false; }
    const UMaterial* Shader = Drops->GetMaterial();
    TestTrue(TEXT("drops above the ridge stay behind the roof"),
        Shader && !Shader->bDisableDepthTest && Shader->TranslucencyPass != MTP_AfterMotionBlur);
    auto* Map = Cast<UTexture2D>(Drops->K2_GetTextureParameterValue(TEXT("SkyCover")));
    if (!TestNotNull(TEXT("mask"), Map)) { return false; }
    TestTrue(TEXT("one unfiltered texel per column"), Map->Filter == TF_Nearest && !Map->SRGB &&
        Map->GetSizeX() == Cover.Extent.Width() && Map->GetSizeY() == Cover.Extent.Height());
    TestTrue(TEXT("dry air after rain"), !Shower->IsVisible());
    Storm->Toggle();
    Storm->Tick(7.f);
    TestTrue(TEXT("rain on"), Shower->GetVisibleFlag() && Shower->GetNumSections() == 1);
    TestEqual(TEXT("falling streaks visible outside the control"), Shower->IsVisible(), !Shower->bHiddenInGame);
    FLinearColor State = Drops->K2_GetVectorParameterValue(TEXT("Storm"));
    TestTrue(TEXT("fully wet"), State.G == 1.f && State.B == 1.f && State.A == 1.f);
    Storm->Toggle();
    Storm->Tick(3.f);
    TestFalse(TEXT("rain off"), Shower->IsVisible());
    State = Drops->K2_GetVectorParameterValue(TEXT("Storm"));
    TestTrue(TEXT("still drying"), State.G == 0.f && State.B > .9f && State.A > .9f);
    if (!Site->IsHidden())
    {
        TSet<FName> Found;
        auto CheckGroup = [&](const UStaticMeshComponent* Group)
        {
            if (!Group) { return; }
            for (UMaterialInterface* Material : Group->GetMaterials())
            {
                auto* Dynamic = Cast<UMaterialInstanceDynamic>(Material);
                if (!Dynamic) { continue; }
                const FName Name = Dynamic->GetMaterial()->GetFName();
                Found.Add(Name);
                if (Name == TEXT("M_NG_WetGround") || Name == TEXT("M_NG_WetPaving"))
                {
                    TestTrue(TEXT("same cover on the road"), Dynamic->K2_GetTextureParameterValue(TEXT("SkyCover")) == Map);
                }
                else if (Name != TEXT("M_NG_Crown") && Name != TEXT("M_NG_Bough")) { continue; }
                TestEqual(TEXT("one clock for rain, puddles and wind"),
                    Dynamic->K2_GetVectorParameterValue(TEXT("Storm")), State);
            }
        };
        for (const auto& Group : Site->Woodland) { CheckGroup(Group); }
        for (const AStaticMeshActor* Piece : Site->Pieces)
        {
            if (Piece) { CheckGroup(Piece->GetStaticMeshComponent()); }
        }
        for (const FName Name : {FName("M_NG_WetGround"), FName("M_NG_WetPaving"), FName("M_NG_Crown"),
                                 FName("M_NG_Bough"), FName("M_NG_Outside")})
        {
            TestTrue(Name.ToString(), Found.Contains(Name));
        }
    }
    Storm->Tick(13.f);
    TestEqual(TEXT("dry again"), FString(Storm->WeatherName()), FString(TEXT("Dry")));
    return true;
}

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FNorthGateTimeTest, "Voxilian.Runtime.NorthGateTime",
    EAutomationTestFlags::ClientContext | EAutomationTestFlags::ProductFilter)

bool FNorthGateTimeTest::RunTest(const FString& Parameters)
{
    UWorld* World = NorthGateGameWorld();
    if (!TestNotNull(TEXT("game world"), World)) { return false; }
    TActorIterator<ANorthGateDaylight> Light(World);
    TActorIterator<ANorthGateSite> Site(World);
    auto* PC = World->GetFirstPlayerController();
    if (!Light || !Site || !PC || !PC->GetPawn()) { return false; }
    TInlineComponentArray<UPointLightComponent*> Lamps(*Light);
    TestEqual(TEXT("lamps only on the matching site"), Lamps.Num(), Site->IsHidden() ? 0 : 2);
    const FVector Rest(-100. * (Site->RestNorth + 4), 150, 350);
    TArray<FVector> Mounts{FVector(3100, 450, 350), Rest};
    for (const auto* Lamp : Lamps)
    {
        const auto* Cage = Cast<UStaticMeshComponent>(Lamp->GetAttachParent());
        if (!TestNotNull(TEXT("lantern mesh"), Cage)) { return false; }
        TestTrue(TEXT("each tie once"), Mounts.Remove(Cage->GetComponentLocation()) == 1);
        TestTrue(TEXT("head clearance"), !Cage->IsCollisionEnabled() && Cage->Bounds.GetBox().Min.Z > 220.);
        TestTrue(TEXT("daytime"), Lamp->Intensity == 0.f && Lamp->Temperature < 3000.f);
    }

    Light->Dawn();
    const float DawnLux = Light->Sun->Intensity;
    const float DawnFog = Light->Haze->FogDensity;
    FMinimalViewInfo View;
    PC->GetPawn()->CalcCamera(0.f, View);
    const float DawnBias = View.PostProcessSettings.AutoExposureBias;
    Light->AdvanceTime();
    TestEqual(TEXT("first frame continuous"), Light->Sun->Intensity, DawnLux);
    Light->Tick(3.f);
    const float Half = Light->Sun->Intensity;
    Light->Tick(3.f);
    TestTrue(TEXT("sun rises smoothly"), DawnLux < Half && Half < Light->Sun->Intensity);
    TestTrue(TEXT("mist clears"), DawnFog > Light->Haze->FogDensity);
    PC->GetPawn()->CalcCamera(0.f, View);
    TestTrue(TEXT("manual camera follows preset"), View.PostProcessSettings.AutoExposureMethod == AEM_Manual
        && DawnBias > View.PostProcessSettings.AutoExposureBias);
    Light->AdvanceTime();
    Light->Tick(6.f);
    TestEqual(TEXT("afternoon reference"), Light->Sun->Intensity, 11.f);
    TestTrue(TEXT("resolve the last lighting samples"), Light->RefreshLighting());
    Light->Tick(2.f);
    TestFalse(TEXT("release extra work after the hold"), Light->RefreshLighting());
    Light->AdvanceTime();
    Light->Tick(3.f);
    const float Dusk = Light->Sun->Intensity;
    PC->GetPawn()->CalcCamera(0.f, View);
    TestTrue(TEXT("refresh indirect light while the sun moves"),
        View.PostProcessSettings.bOverride_LumenFinalGatherLightingUpdateSpeed
        && View.PostProcessSettings.LumenFinalGatherLightingUpdateSpeed > 1.f);
    TestTrue(TEXT("let the sun dim before raising exposure"), View.PostProcessSettings.AutoExposureBias < .5f);
    Light->ChangeSky();
    TestEqual(TEXT("retarget without jump"), Light->Sun->Intensity, Dusk);
    Light->Tick(3.f);
    TestNotNull(TEXT("clouds interpolate"), Cast<UMaterialInstanceDynamic>(Light->Clouds->GetMaterial()));
    Light->Tick(3.f);
    TestTrue(TEXT("moon behind cloud"), Light->Sun->Intensity < DawnLux &&
        Light->Sun->Temperature > 8000.f && Light->Clouds->GetMaterial() == Light->LowCloud);
    for (const auto* Lamp : Lamps)
    {
        TestTrue(TEXT("lit at night"), Lamp->Intensity > 0.f && Lamp->CastShadows);
    }
    Light->AdvanceTime();
    Light->Tick(6.f);
    Light->AfterRain();
    TestEqual(TEXT("wrap to dawn and retain time when clearing sky"), Light->Sun->Intensity, DawnLux);
    Light->FogScale = .5f;
    Light->ExposureOffset = -.75f;
    Light->Dawn();
    PC->GetPawn()->CalcCamera(0.f, View);
    TestEqual(TEXT("haze control"), Light->Haze->FogDensity, .5f * DawnFog);
    TestEqual(TEXT("manual trim"), View.PostProcessSettings.AutoExposureBias, DawnBias - .75f);
    Light->FogScale = 1.f;
    Light->ExposureOffset = 0.f;
    Light->Afternoon();
    PC->GetPawn()->CalcCamera(0.f, View);
    TestFalse(TEXT("no extra tracing for a still pass"), View.PostProcessSettings.bOverride_LumenFinalGatherLightingUpdateSpeed);
    return true;
}

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FNorthGateGameTest, "Voxilian.Runtime.NorthGateStart",
    EAutomationTestFlags::ClientContext | EAutomationTestFlags::ProductFilter)

bool FNorthGateGameTest::RunTest(const FString& Parameters)
{
    UWorld* World = NorthGateGameWorld();
    if (!TestNotNull(TEXT("game world"), World)) { return false; }
    TestEqual(TEXT("default map"), World->GetMapName(), FString(TEXT("NorthGate")));
    const ANorthGateGameMode* Mode = World->GetAuthGameMode<ANorthGateGameMode>();
    APlayerController* PC = World->GetFirstPlayerController();
    if (!TestNotNull(TEXT("North Gate game mode"), Mode) || !TestNotNull(TEXT("player"), PC)) { return false; }
    TestTrue(TEXT("snapshot loaded"), Mode->GetLoadError().IsEmpty() && !Mode->GetTerrain().GetBoxes().IsEmpty());

    TActorIterator<ANorthGateSite> Sites(World);
    if (!TestTrue(TEXT("saved site"), !!Sites)) { return false; }
    const ANorthGateSite* Site = *Sites;
    ++Sites;
    TestTrue(TEXT("one site"), !Sites);
    TestTrue(TEXT("waystation and rest"), Site->HasGeometry() && Site->Pieces.Num() == 113 + 102);
    TestEqual(TEXT("matching revision"), Site->SnapshotHash, Mode->GetTerrain().GetRevision());
    TestEqual(TEXT("source draft revision"), Site->AppliedDraftHash.Len(), 40);
    const int32 North = Site->RestNorth;
    TestTrue(TEXT("rest in the clearing"), North >= -58 && North <= -56);
    const bool bGreybox = UE_BUILD_DEVELOPMENT && FParse::Param(FCommandLine::Get(), TEXT("NorthGateGreybox"));
    TestEqual(TEXT("forest hidden only in greybox"), Site->IsHidden(), bGreybox);
    TInlineComponentArray<URectLightComponent*> Lanterns(Site);
    TestEqual(TEXT("inn lanterns"), Lanterns.Num(), 6);
    for (const URectLightComponent* Light : Lanterns)
    {
        TestEqual(TEXT("only light the matching site"), Light->ShouldRender(), !bGreybox);
        TestTrue(TEXT("warm, shadowed light"), Light->CastShadows && Light->Intensity > 0.f
            && Light->bUseTemperature && Light->Temperature >= 2300.f && Light->Temperature <= 3200.f);
        const FVector P = Light->GetComponentLocation();
        const FIntVector Room(FMath::FloorToInt32(P.Y / 100.), FMath::FloorToInt32(P.Z / 100.),
            FMath::FloorToInt32(-P.X / 100.));
        const FVector Direction = Light->GetForwardVector();
        TestTrue(TEXT("faces west and down into the room"), Direction.Y < -.9 && Direction.Z < 0.);
        TestEqual(TEXT("lamp faces air"), Mode->GetTerrain().MaterialAt(Room), 0);
        TestEqual(TEXT("recess in the oak wall"), Mode->GetTerrain().MaterialAt(Room + FIntVector(1, 0, 0)), 9);
    }
    TArray<FBox> Visuals;
    TSet<FName> Slots;
    int32 Inclusions = 0;
    for (const AStaticMeshActor* Piece : Site->Pieces)
    {
        if (!TestNotNull(TEXT("piece"), Piece)) { return false; }
        TestEqual(TEXT("piece hidden only in greybox"), Piece->IsHidden(), bGreybox);
        TestFalse(TEXT("movement belongs to the world"), Piece->GetStaticMeshComponent()->IsCollisionEnabled());
        int32 Keys = 0;
        for (const FName Tag : Piece->Tags)
        {
            if (Tag.ToString().StartsWith(TEXT("Saltwind.")))
            {
                ++Keys;
                TestFalse(TEXT("unique placement"), Slots.Contains(Tag));
                Slots.Add(Tag);
            }
        }
        TestEqual(TEXT("one stable ID per piece"), Keys, 1);
        if (const UDecalComponent* Decal = Piece->FindComponentByClass<UDecalComponent>())
        {
            ++Inclusions;
            TestEqual(TEXT("socket on the cut face"), Decal->GetAttachSocketName(), FName(TEXT("Fossil")));
            TestTrue(TEXT("cooked socket"), Piece->GetStaticMeshComponent()->DoesSocketExist(TEXT("Fossil")));
            TestEqual(TEXT("decal follows the site"), Decal->ShouldRender(), !bGreybox);
            TestNotNull(TEXT("shell mineral"), Decal->GetDecalMaterial());
        }
        Visuals.Add(Piece->GetStaticMeshComponent()->Bounds.GetBox());
    }
    TestEqual(TEXT("one shell inclusion"), Inclusions, 1);

    // Broad-phase check of every cell centre. A gap under the bench is
    // intentional. Detect the seat as well as solid walls and post bases.
    for (const FIntRect& Pad : {FIntRect(0, -36, 14, -26), FIntRect(1, North, 6, North + 8)})
    for (int32 X = Pad.Min.X; X < Pad.Max.X; ++X)
    for (int32 Z = Pad.Min.Y; Z < Pad.Max.Y; ++Z)
    {
        const FVector Centre = Voxilian::ToUnreal(FVector(X + .5, 0, Z + .5));
        bool bGround = false;
        bool bObstacle = false;
        for (const FBox& Box : Visuals)
        {
            if (!Box.IsInsideXY(Centre)) { continue; }
            bGround |= Box.Min.Z <= 1. && Box.Max.Z >= -1.;
            bObstacle |= Box.Min.Z < 190. && Box.Max.Z > 20.;
        }
        const FIntVector Cell(X, 0, Z);
        TestTrue(TEXT("ground at ") + Cell.ToString(), bGround);
        TestEqual(TEXT("visible blocker at ") + Cell.ToString(), bObstacle, Mode->GetTerrain().MaterialAt(Cell) > 0);
    }

    TestEqual(TEXT("site minimum"), Site->SiteMin, FIntVector(-50, -1, -96));
    TestEqual(TEXT("site maximum"), Site->SiteMax, FIntVector(50, 15, 24));
    TestEqual(TEXT("saved landscape groups"), Site->Woodland.Num(), 25);
    const TSet<FName> Trees{TEXT("SM_NG_Oak"), TEXT("SM_NG_Beech"), TEXT("SM_NG_Fir"),
        TEXT("SM_NG_Spruce"), TEXT("SM_NG_Sapling")};
    TSet<FIntPoint> Stems;
    for (const UInstancedStaticMeshComponent* Group : Site->Woodland)
    {
        if (!TestNotNull(TEXT("saved forest group"), Group)) { return false; }
        TestFalse(TEXT("foliage cannot block a walk"), Group->IsCollisionEnabled());
        bool bHide = false;
#if UE_BUILD_DEVELOPMENT
        const FString Name = Group->GetName();
        const bool bPlant = Trees.Contains(Group->GetFName()) || Name == TEXT("SM_NG_Hazel")
            || Name.StartsWith(TEXT("SM_NG_Fern")) || Name.StartsWith(TEXT("SM_NG_Tuft"));
        bHide = !bGreybox && bPlant && FParse::Param(FCommandLine::Get(), TEXT("NorthGateNoFoliage"));
#endif
        TestEqual(Group->GetName(), Group->IsVisible(), !bHide);
        if (!Trees.Contains(Group->GetFName())) { continue; }
        for (int32 I = 0; I < Group->GetInstanceCount(); ++I)
        {
            FTransform T;
            if (!Group->GetInstanceTransform(I, T, true)) { return false; }
            const FVector P = Voxilian::FromUnreal(T.GetLocation());
            const FIntPoint Cell(FMath::FloorToInt(P.X), FMath::FloorToInt(P.Z));
            TestEqual(TEXT("trunk in draft"), Mode->GetTerrain().MaterialAt({Cell.X, 0, Cell.Y}), 10);
            Stems.Add(Cell);
        }
    }
    TestEqual(TEXT("occupied tree squares"), Stems.Num(), 172);

    // Measure the surviving volume. A ground box crossing a boundary can
    // produce several instances, so a change in box count is insufficient.
    const FBox SiteBox(FVector(-2400, -5000, -100), FVector(9600, 5000, 1500));
    int64 Expected = 0, Drawn = 0;
    for (const Voxilian::FWorldBox& Box : Mode->GetTerrain().GetBoxes())
    {
        const FIntVector Size = Box.Max - Box.Min;
        const FIntVector Cut = Box.Max.ComponentMin(Site->SiteMax) - Box.Min.ComponentMax(Site->SiteMin);
        Expected += Size.X * Size.Y * Size.Z;
        if (!bGreybox && Cut.GetMin() > 0) { Expected -= Cut.X * Cut.Y * Cut.Z; }
    }
    for (TActorIterator<AActor> It(World); It; ++It)
    {
        TInlineComponentArray<UInstancedStaticMeshComponent*> Components(*It);
        for (auto* Mesh : Components)
        {
            if (!Mesh->ComponentHasTag(TEXT("Voxilian.Voxel"))) { continue; }
            for (int32 I = 0; I < Mesh->GetInstanceCount(); ++I)
            {
                FTransform T;
                if (!Mesh->GetInstanceTransform(I, T, true)) { return false; }
                const FBox Box = FBox::BuildAABB(T.GetLocation(), T.GetScale3D() * 50.);
                if (!bGreybox && SiteBox.ExpandBy(-.01).Intersect(Box))
                {
                    AddError(FString::Printf(TEXT("Voxel drawn through the site at %s"), *T.GetLocation().ToString()));
                    return false;
                }
                const FVector Size = T.GetScale3D();
                Drawn += FMath::RoundToInt64(Size.X * Size.Y * Size.Z);
            }
        }
    }
    TestEqual(TEXT("voxel volume around the forest"), Drawn, Expected);
    TestEqual(TEXT("pass between posts"), Mode->GetTerrain().MaterialAt({4, 0, -31}), 0);
    TestEqual(TEXT("stop at the bench"), Mode->GetTerrain().MaterialAt({10, 0, -31}), 9);
    TestEqual(TEXT("stop at the covered seat"), Mode->GetTerrain().MaterialAt({5, 0, North + 4}), 9);
    for (int32 Z = North - 1; Z <= North + 8; ++Z)
    for (int32 X = 2; X < 5; ++X)
    {
        TestEqual(TEXT("walk through from both ends"), Mode->GetTerrain().MaterialAt({X, 0, Z}), 0);
    }

    int32 Starts = 0;
    for (TActorIterator<APlayerStart> It(World); It; ++It)
    {
        ++Starts;
        TestEqual(TEXT("player start"), It->GetActorLocation(), FVector(2550, 50, 100), .01);
    }
    TestEqual(TEXT("single start"), Starts, 1);
    const ANorthGatePawn* Pawn = Cast<ANorthGatePawn>(PC->GetPawn());
    if (!TestNotNull(TEXT("possessed pawn"), Pawn)) { return false; }
    TestNotNull(TEXT("controls"), Cast<UEnhancedInputComponent>(Pawn->InputComponent));
    TestNotNull(TEXT("walkthrough HUD"), Cast<ANorthGateHUD>(PC->GetHUD()));
    TestFalse(TEXT("pointer captured"), PC->bShowMouseCursor);
    TestEqual(TEXT("feet at A"), Pawn->GetActorLocation(), FVector(2550, 50, 0), .01);
    const auto* Camera = Pawn->FindComponentByClass<UCameraComponent>();
    if (!TestNotNull(TEXT("first person"), Camera)) { return false; }
    TestEqual(TEXT("field of view"), Camera->FieldOfView, 90.f);
    const FPostProcessSettings& Settings = Camera->PostProcessSettings;
    TestTrue(TEXT("fixed exposure"), Settings.bOverride_AutoExposureMethod && Settings.AutoExposureMethod == AEM_Manual
        && Settings.bOverride_AutoExposureBias && Settings.AutoExposureBias == 0.f
        && Settings.bOverride_AutoExposureApplyPhysicalCameraExposure && !Settings.AutoExposureApplyPhysicalCameraExposure);
    FVector Eye;
    FRotator View;
    PC->GetPlayerViewPoint(Eye, View);
    TestEqual(TEXT("eye at A"), Eye, FVector(2550, 50, 165), .01);
    TestTrue(TEXT("looking north"), View.Equals(FRotator::ZeroRotator, .01));
    return true;
}
#endif
