#pragma once

#include "CoreMinimal.h"
#include "GameFramework/GameModeBase.h"
#include "GameFramework/HUD.h"
#include "GameFramework/PlayerController.h"
#include "Client/ArrivalReplay.h"
#include "SaltwindGame.generated.h"

class ASaltwindFigure;
class UCameraComponent;
class USkyLightComponent;

// The public arrival opens the engine's empty Entry map. The North Gate
// draft mode and its snapshot never participate in a published session.
UCLASS()
class ASaltwindGameMode : public AGameModeBase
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
    const AActor* Terrain() const { return Floor; }
    ASaltwindFigure* Figure(uint32 Handle) const;

private:
    void Advance();
    void Present();
    UPROPERTY()
    TObjectPtr<UMaterialInterface> Plain;
    UPROPERTY()
    TObjectPtr<UCameraComponent> MarketLens;
    UPROPERTY()
    TObjectPtr<USkyLightComponent> MarketSky;
    Voxilian::Client::FArrivalReplay Replay;
    bool bReplayPaused = false;
    double Accumulator = 0;
    UPROPERTY()
    TObjectPtr<AActor> Floor;
    UPROPERTY()
    TMap<uint32, TObjectPtr<ASaltwindFigure>> Figures;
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
