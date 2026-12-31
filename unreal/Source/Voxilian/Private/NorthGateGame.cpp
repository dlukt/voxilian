#include "NorthGateGame.h"

#include "NorthGateDaylight.h"
#include "NorthGateRun.h"
#include "NorthGateSite.h"
#include "NorthGateWeather.h"
#include "VoxelGeometry.h"
#include "Camera/CameraComponent.h"
#include "Engine/Canvas.h"
#include "Engine/Engine.h"
#include "Engine/LocalPlayer.h"
#include "Engine/StaticMesh.h"
#include "Engine/World.h"
#include "EngineUtils.h"
#include "EnhancedInputComponent.h"
#include "EnhancedInputSubsystems.h"
#include "GameFramework/PlayerController.h"
#include "InputAction.h"
#include "InputMappingContext.h"
#include "InputModifiers.h"
#include "Materials/MaterialInstanceDynamic.h"
#include "Materials/MaterialInterface.h"
#include "Misc/CommandLine.h"
#include "UObject/ConstructorHelpers.h"

DEFINE_LOG_CATEGORY_STATIC(LogNorthGate, Log, All);

namespace
{
const FIntVector Gate(0, 0, -26);
const double EyeHeight = 165.;

// The atlas uses bright swatches for editing. In daylight the unfinished
// blocks beyond the study read as luminous strips through the gate and trees.
UMaterialInterface* Backdrop(AActor* Owner, UMaterialInterface* Plain, int32 Id)
{
    FLinearColor Colour = Voxilian::Palette(Id).Desaturate(.54f) * .21f;
    Colour.A = 1.f;
    UMaterialInstanceDynamic* Tint = UMaterialInstanceDynamic::Create(Plain, Owner);
    Tint->SetVectorParameterValue(TEXT("Color"), Colour);
    return Tint;
}
}

ANorthGateGameMode::ANorthGateGameMode()
{
    DefaultPawnClass = ANorthGatePawn::StaticClass();
    HUDClass = ANorthGateHUD::StaticClass();
    static ConstructorHelpers::FObjectFinder<UStaticMesh> Shape(TEXT("/Engine/BasicShapes/Cube.Cube"));
    static ConstructorHelpers::FObjectFinder<UMaterialInterface> Material(
        TEXT("/Engine/BasicShapes/BasicShapeMaterial.BasicShapeMaterial"));
    Cube = Shape.Object;
    Plain = Material.Object;
}

void ANorthGateGameMode::InitGame(const FString& MapName, const FString& Options, FString& ErrorMessage)
{
    Super::InitGame(MapName, Options, ErrorMessage);
    if (!Terrain.Load(LoadError))
    {
        UE_LOG(LogNorthGate, Error, TEXT("%s"), *LoadError);
        return;
    }
    if (Terrain.MaterialAt(Gate) != 0 || Terrain.MaterialAt(Gate + FIntVector(0, 1, 0)) != 0 ||
        Terrain.MaterialAt(Gate - FIntVector(0, 1, 0)) <= 0)
    {
        LoadError = TEXT("North gate start (0, -26) needs a floor and two clear metres.");
        UE_LOG(LogNorthGate, Error, TEXT("%s"), *LoadError);
        return;
    }
    AActor* Geometry = GetWorld()->SpawnActor<AActor>();
    if (!Cube || !Plain || !Geometry)
    {
        LoadError = TEXT("North Gate geometry is unavailable. Check the game installation.");
        UE_LOG(LogNorthGate, Error, TEXT("%s"), *LoadError);
        return;
    }
    Voxilian::AddWorldRoot(Geometry);
    // Both passes share the map, daylight, snapshot and pawn. The inn
    // lights belong to the finished site along with their fixtures.
    bool bForceGreybox = false;
#if UE_BUILD_DEVELOPMENT
    bForceGreybox = !GIsEditor && FParse::Param(FCommandLine::Get(), TEXT("NorthGateGreybox"));
#endif
    const ANorthGateSite* Site = ANorthGateSite::SelectForPlay(GetWorld(), Terrain.GetRevision(), bForceGreybox);
    Weather = GetWorld()->SpawnActor<ANorthGateWeather>();
    if (Weather) { Weather->Configure(Terrain, Site); }
    TArray<FTransform> Instances[32];
    for (const Voxilian::FWorldBox& Box : Terrain.GetBoxes())
    {
        Voxilian::SplitAtSite(Site, Box.Min, Box.Max, [&](FIntVector Min, FIntVector Max, bool bInside)
        {
            if (!bInside) { Instances[Box.Material].Add(Voxilian::BoxTransform(Min, Max)); }
        });
    }
    for (int32 Id = 1; Id < UE_ARRAY_COUNT(Instances); ++Id)
    {
        if (!Instances[Id].IsEmpty())
        {
            Voxilian::AddBoxInstances(Geometry, Cube, Plain, Id, Instances[Id],
                Site ? Backdrop(Geometry, Plain, Id) : nullptr);
        }
    }
    UE_LOG(LogNorthGate, Display, TEXT("Loaded %d North Gate boxes in %s."), Terrain.GetBoxes().Num(), *MapName);
    const TCHAR* Presentation = Site ? TEXT("matched site") :
        (bForceGreybox ? TEXT("forced greybox") : TEXT("full greybox"));
    UE_LOG(LogNorthGate, Display, TEXT("North Gate presentation: %s (%d placed pieces). Snapshot %s."),
        Presentation, Site ? Site->Pieces.Num() : 0, *Terrain.GetRevision());
}

void ANorthGateGameMode::HandleStartingNewPlayer_Implementation(APlayerController* NewPlayer)
{
    if (LoadError.IsEmpty())
    {
        Super::HandleStartingNewPlayer_Implementation(NewPlayer);
    }
    else
    {
        NewPlayer->SetShowMouseCursor(true);
        NewPlayer->SetInputMode(FInputModeGameAndUI());
    }
}

ANorthGatePawn::ANorthGatePawn()
{
    PrimaryActorTick.bCanEverTick = true;
    SetRootComponent(CreateDefaultSubobject<USceneComponent>(TEXT("Feet")));
    auto* Camera = CreateDefaultSubobject<UCameraComponent>(TEXT("Eyes"));
    Camera->SetupAttachment(GetRootComponent());
    Camera->SetRelativeLocation(FVector(0, 0, EyeHeight));
    Camera->FieldOfView = 90.f;
    Camera->bUsePawnControlRotation = true;
    // Match the fixed EV100 0 of the four reference views. Looking out
    // from beneath the eaves must not wash out the sunlit track.
    FPostProcessSettings& Settings = Camera->PostProcessSettings;
    Settings.bOverride_AutoExposureMethod = true;
    Settings.AutoExposureMethod = AEM_Manual;
    Settings.bOverride_AutoExposureApplyPhysicalCameraExposure = true;
    Settings.AutoExposureApplyPhysicalCameraExposure = false;
    Settings.bOverride_AutoExposureBias = true;
    Settings.AutoExposureBias = 0.f;
}

void ANorthGatePawn::SetupPlayerInputComponent(UInputComponent* Input)
{
    Super::SetupPlayerInputComponent(Input);
    auto* Controls = CastChecked<UEnhancedInputComponent>(Input);
    Mapping = NewObject<UInputMappingContext>(this);
    auto Action = [this](const TCHAR* Name, EInputActionValueType Type)
    {
        auto* InputAction = NewObject<UInputAction>(Mapping, Name);
        InputAction->ValueType = Type;
        return InputAction;
    };

    Move = Action(TEXT("Move"), EInputActionValueType::Axis2D);
    Move->AccumulationBehavior = EInputActionAccumulationBehavior::Cumulative;
    for (const FKey& Key : {EKeys::W, EKeys::A, EKeys::S, EKeys::D})
    {
        auto& Binding = Mapping->MapKey(Move, Key);
        if (Key == EKeys::A || Key == EKeys::S)
        {
            Binding.Modifiers.Add(NewObject<UInputModifierNegate>(Mapping));
        }
        if (Key == EKeys::W || Key == EKeys::S)
        {
            Binding.Modifiers.Add(NewObject<UInputModifierSwizzleAxis>(Mapping));
        }
    }
    Controls->BindActionValue(Move);
    Run = Action(TEXT("Run"), EInputActionValueType::Boolean);
    Mapping->MapKey(Run, EKeys::LeftShift);
    Mapping->MapKey(Run, EKeys::RightShift);
    Controls->BindActionValue(Run);

    auto* View = Action(TEXT("Look"), EInputActionValueType::Axis2D);
    Mapping->MapKey(View, EKeys::Mouse2D);
    Controls->BindAction(View, ETriggerEvent::Triggered, this, &ANorthGatePawn::Look);
    auto* Restart = Action(TEXT("ReturnToGate"), EInputActionValueType::Boolean);
    Mapping->MapKey(Restart, EKeys::R);
    Controls->BindAction(Restart, ETriggerEvent::Started, this, &ANorthGatePawn::ResetAtGate);
    auto* Light = Action(TEXT("ToggleDaylight"), EInputActionValueType::Boolean);
    Mapping->MapKey(Light, EKeys::L);
    Controls->BindAction(Light, ETriggerEvent::Started, this, &ANorthGatePawn::ToggleDaylight);
    auto* Time = Action(TEXT("NextTime"), EInputActionValueType::Boolean);
    Mapping->MapKey(Time, EKeys::T);
    Controls->BindAction(Time, ETriggerEvent::Started, this, &ANorthGatePawn::AdvanceTime);
    auto* Rain = Action(TEXT("ToggleRain"), EInputActionValueType::Boolean);
    Mapping->MapKey(Rain, EKeys::P);
    Controls->BindAction(Rain, ETriggerEvent::Started, this, &ANorthGatePawn::ToggleRain);
    auto* Release = Action(TEXT("ReleasePointer"), EInputActionValueType::Boolean);
    Mapping->MapKey(Release, EKeys::Escape);
    Mapping->MapKey(Release, EKeys::Tab);
    Controls->BindAction(Release, ETriggerEvent::Started, this, &ANorthGatePawn::ReleasePointer);
    auto* Capture = Action(TEXT("CapturePointer"), EInputActionValueType::Boolean);
    Mapping->MapKey(Capture, EKeys::LeftMouseButton);
    Controls->BindAction(Capture, ETriggerEvent::Started, this, &ANorthGatePawn::CapturePointer);
}

void ANorthGatePawn::PawnClientRestart()
{
    RemoveMapping();
    Super::PawnClientRestart();
    APlayerController* PC = Cast<APlayerController>(GetController());
    if (!PC || !PC->GetLocalPlayer() || !Mapping) { return; }
    InputOwner = PC->GetLocalPlayer()->GetSubsystem<UEnhancedInputLocalPlayerSubsystem>();
    if (!InputOwner.IsValid()) { return; }
    InputOwner->AddMappingContext(Mapping, 0);
    TActorIterator<ANorthGateDaylight> Rig(GetWorld());
    Daylight = Rig ? *Rig : nullptr;
    CapturePointer();
    ResetAtGate();
#if UE_BUILD_DEVELOPMENT
    Route = FNorthGateRun::FromCommandLine();
#endif
}

void ANorthGatePawn::RemoveMapping()
{
    if (InputOwner.IsValid() && Mapping) { InputOwner->RemoveMappingContext(Mapping); }
    InputOwner.Reset();
}

void ANorthGatePawn::UnPossessed()
{
    RemoveMapping();
    Super::UnPossessed();
}

void ANorthGatePawn::EndPlay(const EEndPlayReason::Type Reason)
{
    RemoveMapping();
    Super::EndPlay(Reason);
}

void ANorthGatePawn::CapturePointer()
{
    if (APlayerController* PC = Cast<APlayerController>(GetController()))
    {
        PC->SetShowMouseCursor(false);
        PC->SetInputMode(FInputModeGameOnly());
    }
}

void ANorthGatePawn::ReleasePointer()
{
    if (APlayerController* PC = Cast<APlayerController>(GetController()))
    {
        Walk.Reset(Walk.Current().Feet);
        PC->SetShowMouseCursor(true);
        PC->SetInputMode(FInputModeGameAndUI().SetHideCursorDuringCapture(false)
            .SetLockMouseToViewportBehavior(EMouseLockMode::DoNotLock));
    }
}

bool ANorthGatePawn::CanChangeSky() const
{
#if UE_BUILD_DEVELOPMENT
    if (Route) { return false; }
#endif
    const auto* PC = Cast<APlayerController>(GetController());
    return PC && !PC->bShowMouseCursor && Daylight.IsValid();
}

void ANorthGatePawn::ToggleDaylight()
{
    if (CanChangeSky()) { Daylight->ChangeSky(); }
}

void ANorthGatePawn::AdvanceTime()
{
    if (CanChangeSky()) { Daylight->AdvanceTime(); }
}

void ANorthGatePawn::ToggleRain()
{
    const auto* Mode = GetWorld()->GetAuthGameMode<ANorthGateGameMode>();
    if (CanChangeSky() && Mode && Mode->GetWeather()) { Mode->GetWeather()->Toggle(); }
}

const TCHAR* ANorthGatePawn::TimeName() const
{
    return Daylight.IsValid() ? Daylight->TimeName() : TEXT("");
}

void ANorthGatePawn::ResetAtGate()
{
    if (!GetController()) { return; }
    Walk.Reset(FVector(Gate) + FVector(.5, 0, .5));
    SetActorLocation(Voxilian::ToUnreal(Walk.Current().Feet));
    GetController()->SetControlRotation(FRotator::ZeroRotator);
    UE_LOG(LogNorthGate, Display, TEXT("Ready at north gate (0, -26), facing north."));
}

void ANorthGatePawn::Look(const FInputActionValue& Value)
{
    auto* PC = Cast<APlayerController>(GetController());
    if (!PC || PC->bShowMouseCursor) { return; }
    // Enhanced Input already applied the Mouse2D sensitivity from DefaultInput.ini.
    const FVector2D Delta = Value.Get<FVector2D>();
    FRotator Rotation = PC->GetControlRotation();
    Rotation.Yaw += Delta.X;
    Rotation.Pitch = FMath::Clamp(FRotator::NormalizeAxis(Rotation.Pitch) + Delta.Y, -85., 85.);
    PC->SetControlRotation(Rotation);
}

void ANorthGatePawn::Tick(float DeltaSeconds)
{
    Super::Tick(DeltaSeconds);
    auto* PC = Cast<APlayerController>(GetController());
    auto* Controls = Cast<UEnhancedInputComponent>(InputComponent);
    if (!PC || PC->bShowMouseCursor || !Controls || !Move || !Run) { return; }
    const auto* Mode = GetWorld()->GetAuthGameMode<ANorthGateGameMode>();
    if (!Mode || !Mode->GetLoadError().IsEmpty()) { return; }
#if UE_BUILD_DEVELOPMENT
    if (Route)
    {
        Route->Tick(*PC, Mode->GetTerrain(), Walk, DeltaSeconds);
        SetActorLocation(Voxilian::ToUnreal(Walk.Current().Feet));
        return;
    }
#endif
    const FVector2D Axes = Controls->GetBoundActionValue(Move).Get<FVector2D>();
    const bool bRun = Controls->GetBoundActionValue(Run).Get<bool>();
    const auto Intent = Voxilian::FWalkInput::FromControls(Axes, PC->GetControlRotation().Yaw, bRun);
    Walk.Advance(Mode->GetTerrain(), Intent, DeltaSeconds);
    SetActorLocation(Voxilian::ToUnreal(Walk.Current().Feet));
}

void ANorthGatePawn::CalcCamera(float DeltaTime, FMinimalViewInfo& OutResult)
{
    Super::CalcCamera(DeltaTime, OutResult);
    if (Daylight.IsValid())
    {
        FPostProcessSettings& Settings = OutResult.PostProcessSettings;
        Settings.AutoExposureBias = Daylight->ExposureBias();
        if (Daylight->RefreshLighting())
        {
            Settings.bOverride_LumenFinalGatherLightingUpdateSpeed = true;
            Settings.LumenFinalGatherLightingUpdateSpeed = 4.f;
        }
        const float Moon = Daylight->Moonlight();
        if (Moon > 0.f)
        {
            Settings.bOverride_ColorGammaShadows = true;
            Settings.ColorGammaShadows = FVector4(1., 1., 1., 1. + .105 * Moon);
            Settings.bOverride_ColorOffsetShadows = true;
            Settings.ColorOffsetShadows = FVector4(.001, .0016, .0025, 0.) * Moon;
        }
    }
    if (const auto* Mode = GetWorld()->GetAuthGameMode<ANorthGateGameMode>())
    {
        OutResult.Location = Voxilian::ToUnreal(Walk.ViewEye(Mode->GetTerrain(), EyeHeight / 100.));
        OutResult.PerspectiveNearClipPlane = 1.f;
    }
}

void ANorthGateHUD::DrawHUD()
{
    Super::DrawHUD();
    const auto* Mode = GetWorld()->GetAuthGameMode<ANorthGateGameMode>();
    if (!Canvas || !Mode || !PlayerOwner) { return; }
    const float Scale = FMath::Clamp(Canvas->SizeY / 800.f, .9f, 1.8f);
    const FLinearColor Ink(.008f, .022f, .028f, .84f);
    if (!Mode->GetLoadError().IsEmpty())
    {
        DrawRect(Ink, 0, 0, Canvas->SizeX, Canvas->SizeY);
        DrawText(TEXT("North Gate could not start"), FLinearColor::White, 30, 35, GEngine->GetLargeFont(), Scale);
        DrawText(Mode->GetLoadError(), FLinearColor::White, 30, 78, GEngine->GetMediumFont(), Scale);
        return;
    }
    const auto* Walker = Cast<ANorthGatePawn>(PlayerOwner->GetPawn());
    if (!Walker) { return; }
    const FVector Point = Voxilian::FromUnreal(Walker->GetActorLocation());
    const FString Location = FString::Printf(TEXT("NORTH GATE     /     X %d    Z %d     /     %s    ·    %s"),
        FMath::FloorToInt32(Point.X), FMath::FloorToInt32(Point.Z), Walker->TimeName(),
        Mode->GetWeather() ? Mode->GetWeather()->WeatherName() : TEXT(""));
    const bool bFree = PlayerOwner->bShowMouseCursor;
    const FString Controls = bFree ? TEXT("Click to resume") : TEXT("WASD walk    Shift run    R reset    T time    L sky    P rain    Tab cursor");
    UFont* Font = GEngine->GetMediumFont();
    float W, H, LabelWidth, LabelHeight;
    GetTextSize(Controls, W, H, Font, Scale);
    GetTextSize(Location, LabelWidth, LabelHeight, Font, Scale);
    const float Pad = 12 * Scale;
    DrawRect(Ink, Pad, Pad, FMath::Max(W, LabelWidth) + 2 * Pad, LabelHeight + H + 2.5f * Pad);
    DrawText(Location, FLinearColor::White, 2 * Pad, 2 * Pad, Font, Scale);
    DrawText(Controls, FLinearColor(.62f, .9f, .81f), 2 * Pad, 2.5f * Pad + LabelHeight, Font, Scale);
}
