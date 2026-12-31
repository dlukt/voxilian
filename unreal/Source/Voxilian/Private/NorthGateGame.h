#pragma once

#include "CoreMinimal.h"
#include "GameFramework/GameModeBase.h"
#include "GameFramework/HUD.h"
#include "GameFramework/Pawn.h"
#include "MovementV1.h"
#include "NorthGateWorld.h"
#include "NorthGateGame.generated.h"

class UEnhancedInputLocalPlayerSubsystem;
class UInputAction;
class UInputMappingContext;
struct FInputActionValue;

// Offline draft only. This mode is assigned to the North Gate level.
UCLASS()
class ANorthGateGameMode : public AGameModeBase
{
    GENERATED_BODY()

public:
    ANorthGateGameMode();
    virtual void InitGame(const FString& MapName, const FString& Options, FString& ErrorMessage) override;
    virtual void HandleStartingNewPlayer_Implementation(APlayerController* NewPlayer) override;
    const Voxilian::FNorthGateWorld& GetTerrain() const { return Terrain; }
    class ANorthGateWeather* GetWeather() const { return Weather; }
    const FString& GetLoadError() const { return LoadError; }

private:
    UPROPERTY()
    TObjectPtr<UStaticMesh> Cube;
    UPROPERTY()
    TObjectPtr<UMaterialInterface> Plain;
    UPROPERTY(Transient)
    TObjectPtr<class ANorthGateWeather> Weather;
    Voxilian::FNorthGateWorld Terrain;
    FString LoadError;
};

UCLASS()
class ANorthGatePawn : public APawn
{
    GENERATED_BODY()

public:
    ANorthGatePawn();
    virtual void PawnClientRestart() override;
    virtual void SetupPlayerInputComponent(UInputComponent* Input) override;
    virtual void Tick(float DeltaSeconds) override;
    virtual void CalcCamera(float DeltaTime, FMinimalViewInfo& OutResult) override;
    virtual void UnPossessed() override;
    virtual void EndPlay(const EEndPlayReason::Type Reason) override;
    const TCHAR* TimeName() const;

private:
    UPROPERTY(Transient)
    TObjectPtr<UInputMappingContext> Mapping;
    UPROPERTY(Transient)
    TObjectPtr<UInputAction> Move;
    UPROPERTY(Transient)
    TObjectPtr<UInputAction> Run;
    TWeakObjectPtr<UEnhancedInputLocalPlayerSubsystem> InputOwner;
    TWeakObjectPtr<class ANorthGateDaylight> Daylight;
    Voxilian::FWalkClock Walk;
#if UE_BUILD_DEVELOPMENT
    TSharedPtr<class FNorthGateRun> Route;
#endif

    void Look(const FInputActionValue& Value);
    void ToggleDaylight();
    void AdvanceTime();
    void ToggleRain();
    bool CanChangeSky() const;
    void ResetAtGate();
    void ReleasePointer();
    void CapturePointer();
    void RemoveMapping();
};

UCLASS()
class ANorthGateHUD : public AHUD
{
    GENERATED_BODY()

public:
    virtual void DrawHUD() override;
};
