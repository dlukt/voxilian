#pragma once

#include "CoreMinimal.h"
#include "GameFramework/GameModeBase.h"
#include "GameFramework/HUD.h"
#include "GameFramework/PlayerController.h"
#include "Client/ArrivalReplay.h"
#include "MarketTerrain.h"
#include "SaltwindGame.generated.h"

class ASaltwindFigure;
class UCameraComponent;
class USkyLightComponent;

// Both the recording and live sessions show only the server's committed
// state on Entry. The local North Gate export never enters this scene.
UCLASS(Abstract)
class AMarketGameMode : public AGameModeBase
{
    GENERATED_BODY()

public:
    AMarketGameMode();
    virtual void StartPlay() override;
    virtual void Tick(float DeltaSeconds) override;
    const AActor* Terrain() const { return Floor; }
    ASaltwindFigure* Figure(uint32 Handle) const;

protected:
    void PresentMarket(const Voxilian::Client::FWorldState* State, uint32 Tick, bool bLive = false);
    UCameraComponent* Lens() const { return MarketLens; }

private:
    UPROPERTY()
    TObjectPtr<UMaterialInterface> Plain;
    UPROPERTY()
    TObjectPtr<UCameraComponent> MarketLens;
    UPROPERTY()
    TObjectPtr<USkyLightComponent> MarketSky;
    UPROPERTY()
    TObjectPtr<AActor> Floor;
    Voxilian::Client::FMarketTerrain Ground;
    UPROPERTY()
    TMap<uint32, TObjectPtr<ASaltwindFigure>> Figures;
};

UCLASS()
class ASaltwindGameMode : public AMarketGameMode
{
    GENERATED_BODY()

public:
    ASaltwindGameMode();
    virtual void StartPlay() override;
    virtual void Tick(float DeltaSeconds) override;

    void TogglePlayback();
    void Step();
    void InterruptReplay();
    void RestartReplay();
    bool IsReplayPaused() const { return bReplayPaused; }
    const Voxilian::Client::FArrivalReplay& Recording() const { return Replay; }

private:
    void Advance();
    void Present();
    Voxilian::Client::FArrivalReplay Replay;
    bool bReplayPaused = false;
    double Accumulator = 0;
};

UCLASS()
class ASaltwindController : public APlayerController
{
    GENERATED_BODY()

public:
    ASaltwindController();
    virtual void SetupInputComponent() override;
private:
    void PauseReplay();
    void StepReplay();
    void InterruptReplay();
    void RestartReplay();
};

UCLASS()
class ASaltwindHUD : public AHUD
{
    GENERATED_BODY()

public:
    virtual void BeginPlay() override;
    virtual void DrawHUD() override;
    void Refresh(const Voxilian::Client::FWorldState* State);

private:
    float FontScale = 1.f;
    FString Character;
    FString Hand, Pack;
    FString Vitals;
    TMap<uint32, FString> Labels;
};
