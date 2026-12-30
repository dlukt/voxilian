#pragma once

#include "CoreMinimal.h"

#if UE_BUILD_DEVELOPMENT
#include "MovementV1.h"

class APlayerController;

// Opt-in Development walkthrough. Drive the same pawn and collision as WASD.
class FNorthGateRun
{
public:
    static TSharedPtr<FNorthGateRun> FromCommandLine();
    void Tick(APlayerController& PC, const Voxilian::FNorthGateWorld& World, Voxilian::FWalkClock& Walk, double Seconds);

private:
    enum class EMode { Capture, Tour, Profile };
    EMode Mode = EMode::Profile;
    bool bForest = false;
    bool bFailed = false;
    bool bReady = false;
    bool bStarted = false;
    int32 Steps = 0;
    int32 Shot = 0;
    int32 HeldFrames = 0;
    double Hold = 0.;
    TSharedFuture<FString> Saving;
};
#endif
