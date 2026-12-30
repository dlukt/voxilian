#pragma once

#include "DesktopChannel.h"
#include "Saltwind/SaltwindGame.h"
#include "OnlineGame.generated.h"

namespace Voxilian::Client { class SAccountPanel; }

UCLASS()
class AOnlineController : public APlayerController
{
    GENERATED_BODY()

public:
    AOnlineController();
    virtual void SetupInputComponent() override;
    void Enter(uint16 Yaw);
    void Capture(bool bEnable);
    Voxilian::FWalkInput Sample(float Seconds);
    FRotator View() const { return Rotation; }
    bool Walking() const { return bWalking; }
    bool Talking() const { return bTalking; }
    bool Shopping() const { return bShopping; }
    bool Tracking() const { return bTracking; }
    bool ShowingMotion() const { return bMotion; }

private:
    void Menu();
    void ToggleMotion();
    void Talk();
    void TrackFletcher();
    void Nearby();
    void Interact();
    uint8 Directions() const;
    FRotator Rotation = FRotator::ZeroRotator;
    uint8 Suppressed = 0;
    bool bWalking = false, bMotion = false;
    bool bTalking = false, bShopping = false, bTracking = false;
};

UCLASS()
class AOnlineGameMode : public AMarketGameMode
{
    GENERATED_BODY()

public:
    AOnlineGameMode();
    virtual void StartPlay() override;
    virtual void EndPlay(const EEndPlayReason::Type Reason) override;
    virtual void Tick(float DeltaSeconds) override;
    virtual void CalcCamera(float DeltaTime, FMinimalViewInfo& OutResult) override;
    void Resume() { bResume = true; }

    AOnlineController* Controls() const;
    bool HasLoginPanel() const { return Panel.IsValid() && Background != nullptr; }
    Voxilian::Client::FOnlineClient& Account() { return Connection; }

private:
    Voxilian::Client::FDesktopChannel Broker{Voxilian::Client::FDesktopChannel::EKind::Browser};
    Voxilian::Client::FDesktopChannel Socket{Voxilian::Client::FDesktopChannel::EKind::Socket};
    Voxilian::Client::FOnlineClient Connection{Broker, Socket};
    TSharedPtr<Voxilian::Client::SAccountPanel> Panel;

    UPROPERTY()
    TObjectPtr<UTexture2D> Background;
    bool bResume = false;
    uint32 Presented = 0;
};
