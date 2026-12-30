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

    bool HasLoginPanel() const { return Panel.IsValid() && Background != nullptr; }
    Voxilian::Client::FOnlineClient& Account() { return Connection; }

private:
    Voxilian::Client::FDesktopChannel Broker{Voxilian::Client::FDesktopChannel::EKind::Browser};
    Voxilian::Client::FDesktopChannel Socket{Voxilian::Client::FDesktopChannel::EKind::Socket};
    Voxilian::Client::FOnlineClient Connection{Broker, Socket};
    TSharedPtr<Voxilian::Client::SAccountPanel> Panel;

    UPROPERTY()
    TObjectPtr<UTexture2D> Background;
    uint32 Presented = 0;
};
