#include "SaltwindGame.h"
#include "SaltwindFigure.h"
#include "MarketTerrain.h"
#include "NorthGateDaylight.h"
#include "Camera/CameraActor.h"
#include "Camera/CameraComponent.h"
#include "Components/InputComponent.h"
#include "Components/DirectionalLightComponent.h"
#include "Components/SkyLightComponent.h"
#include "Engine/World.h"
#include "HAL/IConsoleManager.h"
#include "InputCoreTypes.h"
#include "Materials/MaterialInterface.h"
#include "Misc/CommandLine.h"
#include "UObject/ConstructorHelpers.h"

DEFINE_LOG_CATEGORY_STATIC(LogSaltwind, Log, All);

ASaltwindGameMode::ASaltwindGameMode()
{
    HUDClass = ASaltwindHUD::StaticClass();
    PlayerControllerClass = ASaltwindController::StaticClass();
}

AMarketGameMode::AMarketGameMode()
{
    DefaultPawnClass = nullptr;
    PrimaryActorTick.bCanEverTick = true;
    static ConstructorHelpers::FObjectFinder<UMaterialInterface> Color(
        TEXT("/Engine/BasicShapes/BasicShapeMaterial.BasicShapeMaterial"));
    Plain = Color.Object;
}

void AMarketGameMode::StartPlay()
{
    Super::StartPlay();
    auto* PC = GetWorld()->GetFirstPlayerController();
    auto* Camera = GetWorld()->SpawnActor<ACameraActor>(FVector(-313, 210, 192), FRotator(-13.75, -16, 0));
    if (PC && Camera)
    {
        auto* CameraLens = Camera->GetCameraComponent();
        MarketLens = CameraLens;
        CameraLens->SetConstraintAspectRatio(false);
        CameraLens->FieldOfView = 72.f;
        CameraLens->bOverrideAspectRatioAxisConstraint = true;
        CameraLens->SetAspectRatioAxisConstraint(AspectRatio_MaintainXFOV);
        auto& Exposure = CameraLens->PostProcessSettings;
        Exposure.bOverride_AutoExposureMethod = true;
        Exposure.AutoExposureMethod = AEM_Manual;
        Exposure.bOverride_AutoExposureApplyPhysicalCameraExposure = true;
        Exposure.AutoExposureApplyPhysicalCameraExposure = false;
        Exposure.bOverride_AutoExposureBias = true;
        Exposure.AutoExposureBias = 0.f;
        PC->SetViewTarget(Camera);
    }
    if (auto* Sky = GetWorld()->SpawnActor<ANorthGateDaylight>())
    {
        Sky->AfterRain();
        // Side light through the lane between the two market awnings.
        Sky->Sun->SetWorldRotation(FRotator(-24, -82, 0));
        Sky->Sun->SetIntensity(8.5f);
        Sky->Sun->SetTemperature(4900.f);
        MarketSky = Sky->Sky;
    }
}

void ASaltwindGameMode::StartPlay()
{
    Super::StartPlay();
    bReplayPaused = FParse::Param(FCommandLine::Get(), TEXT("ArrivalPaused"));
    RestartReplay();
}

void AMarketGameMode::Tick(float DeltaSeconds)
{
    Super::Tick(DeltaSeconds);
    // Low reduces the skylight to 1/8 for the open North Gate landscape.
    // Match the shaded awnings here without changing global scalability.
    static const auto* GI = IConsoleManager::Get().FindConsoleVariable(TEXT("sg.GlobalIlluminationQuality"));
    if (MarketSky) { MarketSky->SetIntensity(GI && GI->GetInt() == 0 ? 13.6f : 1.7f); }
    if (const auto* PC = GetWorld()->GetFirstPlayerController(); PC && MarketLens)
    {
        int32 W = 0, H = 0;
        PC->GetViewportSize(W, H);
        // Keep at least the 16:9 frame in view, even on an ultrawide monitor.
        const float Wider = H > 0 ? FMath::Max(1.f, (W * 9.f) / (H * 16.f)) : 1.f;
        MarketLens->FieldOfView = FMath::RadiansToDegrees(2.f * FMath::Atan(Wider * FMath::Tan(FMath::DegreesToRadians(36.f))));
    }
}

void ASaltwindGameMode::Tick(float DeltaSeconds)
{
    Super::Tick(DeltaSeconds);
    if (bReplayPaused || Replay.Status() != Voxilian::Client::EPlayback::Running) { return; }
    Accumulator += DeltaSeconds;
    constexpr double Interval = 1. / 20.;
    while (Accumulator >= Interval && Replay.Status() == Voxilian::Client::EPlayback::Running)
    {
        Accumulator -= Interval;
        Advance();
    }
}

void ASaltwindGameMode::TogglePlayback()
{
    if (Replay.Status() == Voxilian::Client::EPlayback::Running) { bReplayPaused = !bReplayPaused; }
}

void ASaltwindGameMode::InterruptReplay()
{
    Accumulator = 0.;
    Replay.Stop();
    Present();
}

void ASaltwindGameMode::RestartReplay()
{
    InterruptReplay();
    if (!Replay.Start()) { UE_LOG(LogSaltwind, Error, TEXT("Cannot load the Saltwind arrival.")); }
    Present();
}

void ASaltwindGameMode::Step()
{
    if (bReplayPaused && Replay.Status() == Voxilian::Client::EPlayback::Running)
    {
        Accumulator = 0.;
        Advance();
    }
}

void ASaltwindGameMode::Advance()
{
    const int32 Before = Replay.Consumed();
    if (!Replay.Advance()) { UE_LOG(LogSaltwind, Error, TEXT("Rejected Saltwind replay frame %d"), Replay.Consumed() + 1); }
    if (Replay.Consumed() != Before || Replay.Status() == Voxilian::Client::EPlayback::Failed) { Present(); }
}

ASaltwindFigure* AMarketGameMode::Figure(uint32 Handle) const
{
    return Figures.FindRef(Handle).Get();
}

void ASaltwindGameMode::Present()
{
    const auto* State = Replay.Session().Visible();
    if (APlayerController* PC = GetWorld()->GetFirstPlayerController())
    {
        if (auto* HUD = Cast<ASaltwindHUD>(PC->GetHUD())) { HUD->Refresh(State); }
    }
    PresentMarket(State, Replay.Tick());
}

void AMarketGameMode::PresentMarket(const Voxilian::Client::FWorldState* State, uint32 Stamp, bool bLive)
{
    for (auto It = Figures.CreateIterator(); It; ++It)
    {
        if (!State || !State->InView(It.Key()))
        {
            It.Value()->Destroy();
            It.RemoveCurrent();
        }
    }
    if (!State)
    {
        if (Floor) { Floor->Destroy(); Floor = nullptr; Ground = {}; }
        return;
    }
    if (!Floor)
    {
        Floor = GetWorld()->SpawnActor<AActor>();
        UE_LOG(LogSaltwind, Display, TEXT("World ready at %u with %d cells and %d chunks."),
            Stamp, State->Cells.Num(), State->Chunks.Num());
    }
    Ground.Sync(*Floor, *State, Plain);
    for (const auto& Row : State->Entities)
    {
        if (!State->InView(Row.Key)) { continue; }
        ASaltwindFigure* Person = Figure(Row.Key);
        const uint32 Traveler = bLive ? State->Coat(Row.Key) : 0;
        if (Person && Person->TravelerCoat() != Traveler)
        {
            Person->Destroy();
            Person = nullptr;
        }
        if (!Person)
        {
            Person = GetWorld()->SpawnActor<ASaltwindFigure>();
            Person->Dress(Row.Value, Plain, Traveler);
            Figures.Add(Row.Key, Person);
        }
        Person->Pose(Row.Value);
    }
}

ASaltwindController::ASaltwindController()
{
    bAutoManageActiveCameraTarget = false;
}

void ASaltwindController::SetupInputComponent()
{
    Super::SetupInputComponent();
    for (const FKey& Key : {EKeys::SpaceBar, EKeys::Gamepad_FaceButton_Bottom})
    {
        InputComponent->BindKey(Key, IE_Pressed, this, &ASaltwindController::PauseReplay);
    }
    for (const FKey& Key : {EKeys::Period, EKeys::Gamepad_RightShoulder})
    {
        InputComponent->BindKey(Key, IE_Pressed, this, &ASaltwindController::StepReplay);
    }
    for (const FKey& Key : {EKeys::X, EKeys::Gamepad_FaceButton_Right})
    {
        InputComponent->BindKey(Key, IE_Pressed, this, &ASaltwindController::InterruptReplay);
    }
    for (const FKey& Key : {EKeys::R, EKeys::Gamepad_FaceButton_Left})
    {
        InputComponent->BindKey(Key, IE_Pressed, this, &ASaltwindController::RestartReplay);
    }
}

void ASaltwindController::PauseReplay()
{
    if (auto* Game = GetWorld()->GetAuthGameMode<ASaltwindGameMode>()) { Game->TogglePlayback(); }
}

void ASaltwindController::StepReplay()
{
    if (auto* Game = GetWorld()->GetAuthGameMode<ASaltwindGameMode>()) { Game->Step(); }
}

void ASaltwindController::InterruptReplay()
{
    if (auto* Game = GetWorld()->GetAuthGameMode<ASaltwindGameMode>()) { Game->InterruptReplay(); }
}

void ASaltwindController::RestartReplay()
{
    if (auto* Game = GetWorld()->GetAuthGameMode<ASaltwindGameMode>()) { Game->RestartReplay(); }
}
