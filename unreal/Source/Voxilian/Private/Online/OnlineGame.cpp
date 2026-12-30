#include "OnlineGame.h"

#include "AccountPanel.h"
#include "VoxelGeometry.h"
#include "Camera/CameraComponent.h"
#include "Components/InputComponent.h"
#include "Framework/Application/SlateApplication.h"
#include "InputCoreTypes.h"
#include "Saltwind/SaltwindFigure.h"
#include "Engine/GameViewportClient.h"
#include "Engine/Texture2D.h"
#include "Engine/World.h"
#include "ImageUtils.h"
#include "Misc/Paths.h"

AOnlineController::AOnlineController()
{
    bAutoManageActiveCameraTarget = false;
    bShowMouseCursor = true;
}

void AOnlineController::SetupInputComponent()
{
    Super::SetupInputComponent();
    for (const FKey& Key : {EKeys::Tab, EKeys::Escape, EKeys::Gamepad_Special_Right})
    {
        InputComponent->BindKey(Key, IE_Pressed, this, &AOnlineController::Menu);
    }
    InputComponent->BindKey(EKeys::Enter, IE_Pressed, this, &AOnlineController::Talk);
    InputComponent->BindKey(EKeys::M, IE_Pressed, this, &AOnlineController::TrackFletcher);
    InputComponent->BindKey(EKeys::N, IE_Pressed, this, &AOnlineController::Nearby);
    InputComponent->BindKey(EKeys::E, IE_Pressed, this, &AOnlineController::Interact);
    InputComponent->BindKey(EKeys::F3, IE_Pressed, this, &AOnlineController::ToggleMotion);
}

void AOnlineController::Enter(uint16 Yaw)
{
    Rotation = FRotator(-7., Yaw * (360. / 4096.), 0.);
    bMotion = bTracking = false;
    Capture(FSlateApplication::Get().IsActive());
}

void AOnlineController::Capture(bool bEnable)
{
    bTalking = bShopping = false;
    bWalking = bEnable;
    SetShowMouseCursor(!bEnable);
    if (bEnable)
    {
        // A key held in a form, chat or another window is not a new walk.
        Suppressed = Directions();
        SetInputMode(FInputModeGameOnly());
    }
    else
    {
        SetInputMode(FInputModeGameAndUI().SetHideCursorDuringCapture(false)
            .SetLockMouseToViewportBehavior(EMouseLockMode::DoNotLock));
    }
}

void AOnlineController::Menu()
{
    if (bWalking) { Capture(false); }
    else if (bTalking || bShopping)
    {
        // Clicking outside a sheet or on a disabled button gives key
        // events back to the viewport. Keep Escape available there too.
        if (auto* Mode = GetWorld()->GetAuthGameMode<AOnlineGameMode>()) { Mode->Resume(); }
    }
}

void AOnlineController::ToggleMotion()
{
    if (bWalking) { bMotion = !bMotion; }
}

void AOnlineController::Talk()
{
    if (!bWalking) { return; }
    Capture(false);
    bTalking = true;
}

void AOnlineController::TrackFletcher()
{
    if (bWalking) { bTracking = !bTracking; }
}

void AOnlineController::Nearby()
{
    if (!bWalking) { return; }
    Capture(false);
    bShopping = true;
}

void AOnlineController::Interact()
{
    if (!bWalking) { return; }
    auto* Mode = GetWorld()->GetAuthGameMode<AOnlineGameMode>();
    const auto* World = Mode ? Mode->Account().Session().Visible() : nullptr;
    if (World && World->Fletcher().Facing(View())) { Nearby(); }
    else { bTracking = true; }
}

uint8 AOnlineController::Directions() const
{
    using Voxilian::FWalkInput;
    uint8 Held = 0;
    if (IsInputKeyDown(EKeys::W)) { Held |= FWalkInput::Forward; }
    if (IsInputKeyDown(EKeys::S)) { Held |= FWalkInput::Back; }
    if (IsInputKeyDown(EKeys::A)) { Held |= FWalkInput::Left; }
    if (IsInputKeyDown(EKeys::D)) { Held |= FWalkInput::Right; }
    return Held;
}

Voxilian::FWalkInput AOnlineController::Sample(float Seconds)
{
    float X = 0, Y = 0;
    GetInputMouseDelta(X, Y);
    const double Turn = 90. * FMath::Clamp(Seconds, 0.f, .1f);
    const int32 Right = int32(IsInputKeyDown(EKeys::Right)) - int32(IsInputKeyDown(EKeys::Left));
    const int32 Up = int32(IsInputKeyDown(EKeys::Up)) - int32(IsInputKeyDown(EKeys::Down));
    Rotation.Yaw = FRotator::NormalizeAxis(Rotation.Yaw + 2. * X + Turn * Right);
    Rotation.Pitch = FMath::Clamp(Rotation.Pitch + 2. * Y + Turn * Up, -85., 85.);
    auto Input = Voxilian::FWalkInput::FromControls(FVector2D::ZeroVector, Rotation.Yaw,
        IsInputKeyDown(EKeys::LeftShift) || IsInputKeyDown(EKeys::RightShift));
    const uint8 Held = Directions();
    Suppressed &= Held;
    Input.Held = Held & ~Suppressed;
    return Input;
}

AOnlineGameMode::AOnlineGameMode()
{
    PlayerControllerClass = AOnlineController::StaticClass();
}

void AOnlineGameMode::StartPlay()
{
    Super::StartPlay();
    if (auto* Viewport = GetWorld()->GetGameViewport())
    {
#if WITH_EDITOR
        const FString Path = FPaths::ProjectDir() / TEXT("../docs/media/saltwind-waystation-concept.png");
#else
        const FString Path = FPaths::ProjectContentDir() / TEXT("WorldData/Waystation.png");
#endif
        Background = FImageUtils::ImportFileAsTexture2D(Path);
        if (!Background) { UE_LOG(LogTemp, Warning, TEXT("Missing Saltwind sign-in art.")); }
        Viewport->AddViewportWidgetContent(SAssignNew(Panel, Voxilian::Client::SAccountPanel, this, Background.Get()));
        if (auto* PC = Controls())
        {
            PC->Capture(false);
            PC->SetViewTarget(this);
        }
    }
}

AOnlineController* AOnlineGameMode::Controls() const
{
    return Cast<AOnlineController>(GetWorld()->GetFirstPlayerController());
}

void AOnlineGameMode::EndPlay(const EEndPlayReason::Type Reason)
{
    if (Panel && GetWorld()->GetGameViewport()) { GetWorld()->GetGameViewport()->RemoveViewportWidgetContent(Panel.ToSharedRef()); }
    Panel.Reset();
    Broker.Stop();
    Socket.Stop();
    Super::EndPlay(Reason);
}

void AOnlineGameMode::CalcCamera(float DeltaTime, FMinimalViewInfo& OutResult)
{
    if (!Lens()) { Super::CalcCamera(DeltaTime, OutResult); return; }
    Lens()->GetCameraView(DeltaTime, OutResult);
    // Keep the 1 cm near plane within the same 2.5 cm margin as North Gate.
    OutResult.PerspectiveNearClipPlane = 1.f;
}

void AOnlineGameMode::Tick(float DeltaSeconds)
{
    Super::Tick(DeltaSeconds);
    auto* PC = Controls();
    TOptional<Voxilian::FWalkInput> Control;
    if (PC && PC->Walking())
    {
        auto* View = GetWorld()->GetGameViewport();
        if (!FSlateApplication::Get().IsActive() || !View || !View->Viewport || !View->Viewport->HasFocus())
        {
            PC->Capture(false);
        }
        else { Control = PC->Sample(DeltaSeconds); }
    }
    const bool bInWorld = Terrain() != nullptr;
    Connection.Tick(FPlatformTime::Seconds(), Control);
    const auto& Session = Connection.Session();
    const auto* State = Session.Visible();
    if ((State && (!Terrain() || Session.LastServerSeq() != Presented)) || (!State && Terrain()))
    {
        Presented = Session.LastServerSeq();
        PresentMarket(State, Session.ServerTick(), true);
    }
    if (PC && State && !bInWorld)
    {
        PC->Enter(Connection.Walk().Current().Yaw);
    }
    // Apply after Slate has finished dispatching the button click. Until
    // then the button still owns focus and the viewport would release it.
    if (bResume)
    {
        if (PC && State && FSlateApplication::Get().IsActive())
        {
            Connection.DismissNotice();
            PC->Capture(true);
        }
        bResume = false;
    }
    if (PC && PC->Walking() && Connection.Screen() != Voxilian::Client::EScreen::Playing) { PC->Capture(false); }
    if (PC && State && Lens())
    {
        const auto Eye = Connection.Walk().Eye(*State);
        const FVector Position = Voxilian::ToUnreal(Eye);
        Lens()->FieldOfView = 90.f;
        Lens()->GetOwner()->SetActorLocationAndRotation(Position, PC->View());
        // Players may share a spawn or pass through an NPC in v1.
        // Never look through a head, even while prediction leads the owner.
        for (const auto& Pair : State->Entities)
        {
            if (auto* Person = Figure(Pair.Key))
            {
                const FVector Head = Person->GetActorLocation() + FVector(0., 0., 165.);
                const bool bInside = FVector::DistSquared(Position, Head) < FMath::Square(32.);
                const bool bHide = Pair.Key == State->Self || bInside;
                if (bHide != Person->IsHidden()) { Person->SetActorHiddenInGame(bHide); }
            }
        }
    }
    if (Panel) { Panel->Sync(); }
}
