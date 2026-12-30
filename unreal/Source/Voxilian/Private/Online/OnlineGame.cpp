#include "OnlineGame.h"

#include "AccountPanel.h"
#include "VoxelGeometry.h"
#include "Camera/CameraComponent.h"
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
        if (APlayerController* PC = GetWorld()->GetFirstPlayerController())
        {
            PC->SetInputMode(FInputModeGameAndUI().SetHideCursorDuringCapture(false)
                .SetLockMouseToViewportBehavior(EMouseLockMode::DoNotLock));
        }
    }
}

void AOnlineGameMode::EndPlay(const EEndPlayReason::Type Reason)
{
    if (Panel && GetWorld()->GetGameViewport()) { GetWorld()->GetGameViewport()->RemoveViewportWidgetContent(Panel.ToSharedRef()); }
    Panel.Reset();
    Broker.Stop();
    Socket.Stop();
    Super::EndPlay(Reason);
}

void AOnlineGameMode::Tick(float DeltaSeconds)
{
    Super::Tick(DeltaSeconds);
    Connection.Tick(FPlatformTime::Seconds());
    const auto& Session = Connection.Session();
    const auto* State = Session.Visible();
    if ((State && (!Terrain() || Session.LastServerSeq() != Presented)) || (!State && Terrain()))
    {
        Presented = Session.LastServerSeq();
        PresentMarket(State, Session.ServerTick());
        if (State && Lens())
        {
            const auto& Owner = State->Entities.FindChecked(State->Self);
            Lens()->GetOwner()->SetActorLocation(Voxilian::ToUnreal(FVector(Owner.Pos) / 1000.) + FVector(-313, 210, 192));
        }
    }
    if (Panel) { Panel->Sync(); }
}
