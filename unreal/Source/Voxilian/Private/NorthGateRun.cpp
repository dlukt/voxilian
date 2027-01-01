#include "NorthGateRun.h"

#if UE_BUILD_DEVELOPMENT
#include "NorthGateForestRun.h"
#include "GameFramework/HUD.h"
#include "GameFramework/PlayerController.h"
#include "Misc/CommandLine.h"
#include "Misc/Paths.h"
#include "ProfilingDebugging/CsvProfiler.h"
#include "UnrealClient.h"

DEFINE_LOG_CATEGORY_STATIC(LogNorthGateRun, Log, All);

namespace
{
constexpr int32 GateLap = 20 * Voxilian::FWalkState::Rate;
constexpr int32 Run = 60 * Voxilian::FWalkState::Rate;
constexpr int32 GateShots[] = {0, 65, 105, 209};

// Each leg uses an integer number of walk ticks. Turn in place at the
// forecourt, beside the bench and back at the gate. Face north at 20 s.
FRotator View(double T)
{
    auto Ramp = [T](double A, double B) { return FMath::Clamp((T - A) / (B - A), 0., 1.); };
    const double Yaw = 90. * Ramp(29, 65) + 180. * Ramp(137, 209) - 90. * Ramp(263, 299)
        + 180. * Ramp(328, GateLap);
    return FRotator(-6. * (Ramp(75, 105) - Ramp(209, 250)), Yaw, 0.);
}

bool AtStop(int32 T, const Voxilian::FWalkState& State)
{
    switch (T)
    {
    case 0:
    case 328: return State.Feet.Equals({.5, 0, -25.5}, 1.e-6);
    case 29:
    case 263: return State.Feet.Equals({.5, 0, -30.575}, 1.e-6);
    case 105: return State.Feet.Equals({7.5, 0, -30.575}, 1.e-6);
    case 123: return State.bBlocked && State.Feet.Equals({9.95, 0, -30.575}, 1.e-6);
    default: return true;
    }
}
}

TSharedPtr<FNorthGateRun> FNorthGateRun::FromCommandLine()
{
    FString Mode;
    if (GIsEditor || !FParse::Value(FCommandLine::Get(), TEXT("NorthGateRun="), Mode)) { return {}; }
    auto Route = MakeShared<FNorthGateRun>();
    Route->bForest = FParse::Param(FCommandLine::Get(), TEXT("NorthGateForest"));
    if (Mode == TEXT("Capture")) { Route->Mode = EMode::Capture; }
    else if (Mode == TEXT("Tour")) { Route->Mode = EMode::Tour; }
    else if (Mode != TEXT("Profile"))
    {
        UE_LOG(LogNorthGateRun, Error, TEXT("Use -NorthGateRun=Capture, Tour or Profile."));
        FPlatformMisc::RequestExitWithStatus(false, 1, TEXT("Invalid North Gate run"));
        return {};
    }
    return Route;
}

void FNorthGateRun::Tick(APlayerController& PC, const Voxilian::FNorthGateWorld& World,
    Voxilian::FWalkClock& Walk, double Seconds)
{
    if (Saving.IsValid())
    {
        if (Saving.IsReady())
        {
            UE_LOG(LogNorthGateRun, Display, TEXT("Saved profile %s"), *Saving.Get());
            FPlatformMisc::RequestExitWithStatus(false, Saving.Get().IsEmpty() ? 1 : 0, TEXT("North Gate profile"));
        }
        return;
    }
    if (!bReady || Mode == EMode::Profile)
    {
        if (GFrameCounter < 2) { return; }
        int32 Width, Height;
        PC.GetViewportSize(Width, Height);
        // A window manager can resize the game even with -ForceRes.
        if (Mode == EMode::Profile && (Width != 1920 || Height != 1080))
        {
            UE_LOG(LogNorthGateRun, Error, TEXT("Profile needs 1920 x 1080, got %d x %d."), Width, Height);
            FPlatformMisc::RequestExitWithStatus(false, 1, TEXT("North Gate profile size"));
            return;
        }
        if (!bReady)
        {
            UE_LOG(LogNorthGateRun, Display, TEXT("First view at A, %d x %d."), Width, Height);
            bReady = true;
        }
    }
    const int32 Lap = bForest ? Voxilian::ForestRun::Lap : GateLap;
    const TConstArrayView<int32> Shots = bForest ? MakeArrayView(Voxilian::ForestRun::Shots) : MakeArrayView(GateShots);
    const auto Look = bForest ? Voxilian::ForestRun::View : View;
    const auto OnCourse = bForest ? Voxilian::ForestRun::OnCourse : AtStop;
    const bool bSingleLap = Mode != EMode::Profile;
    if (bSingleLap)
    {
        if (AHUD* HUD = PC.GetHUD()) { HUD->bShowHUD = false; }
        if (Shot < Shots.Num() && Steps == Shots[Shot])
        {
            PC.SetControlRotation(Look(Steps));
            if (Hold == 0.) { Walk.Reset(Walk.Current().Feet); }
            Hold += Seconds;
            // A cold pipeline stall can consume the whole first second.
            // Give the sky capture, Lumen history and texture streaming
            // actual frames to settle on the two visual passes.
            ++HeldFrames;
            if (Hold >= 1. && HeldFrames >= 60)
            {
                const FString Label = bForest ? FString::Printf(TEXT("Forest-%02d"), Shot)
                                              : FString::Printf(TEXT("%c"), 'A' + Shot);
                UE_LOG(LogNorthGateRun, Display, TEXT("View %s after %d frames (%.2f s)."), *Label, HeldFrames, Hold);
                // Keep the screenshot readback and PNG write out of the
                // real-time screen recording. Tour only holds the view.
                if (Mode == EMode::Capture)
                {
                    const FString File = FString::Printf(TEXT("NorthGate-%s.png"), *Label);
                    FScreenshotRequest::RequestScreenshot(FPaths::ScreenShotDir() / File, false, true);
                }
                Hold = 0.;
                HeldFrames = 0;
                ++Shot;
            }
            return;
        }
    }
    else
    {
        // The profiler supplies FrameTime, GameThreadTime, RenderThreadTime and GPUTime.
        // Keep startup and the first complete lap in the file as run zero.
        if (Steps == 0 && !FCsvProfiler::IsCapturing())
        {
            if (!bStarted)
            {
                FCsvProfiler::Get()->BeginCapture();
                bStarted = true;
            }
            return;
        }
        const int32 Group = Steps < Lap ? 0 : 1 + (Steps - Lap) / Run;
        CSV_CUSTOM_STAT_MINIMAL_GLOBAL(GateRun, Group, ECsvCustomStatOp::Set);
        CSV_CUSTOM_STAT_MINIMAL_GLOBAL(GateStep, Steps % Lap, ECsvCustomStatOp::Set);
        CSV_CUSTOM_STAT_MINIMAL_GLOBAL(GateX, float(Walk.Current().Feet.X), ECsvCustomStatOp::Set);
        CSV_CUSTOM_STAT_MINIMAL_GLOBAL(GateZ, float(Walk.Current().Feet.Z), ECsvCustomStatOp::Set);
    }

    const int32 Total = bSingleLap ? Lap : Lap + 3 * Run;
    Walk.Advance(World, Seconds, [&]
    {
        if (Steps >= Total || (bSingleLap && Shot < Shots.Num() && Steps == Shots[Shot]))
        {
            return Voxilian::FWalkInput{};
        }
        const int32 T = Steps++ % Lap;
        if (!OnCourse(T, Walk.Current())) { bFailed = true; }
        if (bForest) { return Voxilian::ForestRun::Input(T); }
        const bool bWalk = T < 29 || (T >= 65 && T < 123) || (T >= 209 && T < 263) || (T >= 299 && T < 328);
        return Voxilian::FWalkInput::FromControls({0., bWalk ? 1. : 0.}, View(T).Yaw, false);
    });
    PC.SetControlRotation(Look(Steps % Lap + Walk.FrameFraction()));
    if (bFailed || (Steps == Total && !OnCourse(0, Walk.Current())))
    {
        UE_LOG(LogNorthGateRun, Error, TEXT("Route diverged near tick %d at %s."), Steps, *Walk.Current().Feet.ToString());
        FPlatformMisc::RequestExitWithStatus(false, 1, TEXT("North Gate route failed"));
        return;
    }
    if (Steps == Total)
    {
        UE_LOG(LogNorthGateRun, Display, TEXT("%s complete. Back at A after %d ticks."),
            bForest ? TEXT("Forest route") : TEXT("Route"), Total);
        if (bSingleLap) { FPlatformMisc::RequestExit(false, TEXT("North Gate walkthrough")); }
        else { Saving = FCsvProfiler::Get()->EndCapture(); }
    }
}
#endif
