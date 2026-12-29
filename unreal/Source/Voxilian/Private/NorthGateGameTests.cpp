#include "NorthGateGame.h"

#if WITH_DEV_AUTOMATION_TESTS
#include "Camera/CameraComponent.h"
#include "Engine/Engine.h"
#include "Engine/World.h"
#include "EngineUtils.h"
#include "EnhancedInputComponent.h"
#include "GameFramework/PlayerController.h"
#include "GameFramework/PlayerStart.h"
#include "Misc/AutomationTest.h"

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FNorthGateGameTest, "Voxilian.Runtime.NorthGateStart",
    EAutomationTestFlags::ClientContext | EAutomationTestFlags::ProductFilter)

bool FNorthGateGameTest::RunTest(const FString& Parameters)
{
    // Let -game load the configured map and possess a player before the test.
    // Opening the map here would mask a broken GameDefaultMap on a fresh install.
    UWorld* World = nullptr;
    for (const FWorldContext& Context : GEngine->GetWorldContexts())
    {
        if (Context.WorldType == EWorldType::Game) { World = Context.World(); break; }
    }
    if (!TestNotNull(TEXT("game world"), World)) { return false; }
    TestEqual(TEXT("default map"), World->GetMapName(), FString(TEXT("NorthGate")));
    const ANorthGateGameMode* Mode = World->GetAuthGameMode<ANorthGateGameMode>();
    APlayerController* PC = World->GetFirstPlayerController();
    if (!TestNotNull(TEXT("North Gate game mode"), Mode) || !TestNotNull(TEXT("player"), PC)) { return false; }
    TestTrue(TEXT("snapshot loaded"), Mode->GetLoadError().IsEmpty() && !Mode->GetTerrain().GetBoxes().IsEmpty());

    int32 Starts = 0;
    for (TActorIterator<APlayerStart> It(World); It; ++It)
    {
        ++Starts;
        TestEqual(TEXT("player start"), It->GetActorLocation(), FVector(2550, 50, 100), .01);
    }
    TestEqual(TEXT("single start"), Starts, 1);
    const ANorthGatePawn* Pawn = Cast<ANorthGatePawn>(PC->GetPawn());
    if (!TestNotNull(TEXT("possessed pawn"), Pawn)) { return false; }
    TestNotNull(TEXT("controls"), Cast<UEnhancedInputComponent>(Pawn->InputComponent));
    TestNotNull(TEXT("walkthrough HUD"), Cast<ANorthGateHUD>(PC->GetHUD()));
    TestFalse(TEXT("pointer captured"), PC->bShowMouseCursor);
    TestEqual(TEXT("feet at A"), Pawn->GetActorLocation(), FVector(2550, 50, 0), .01);
    const auto* Camera = Pawn->FindComponentByClass<UCameraComponent>();
    if (!TestNotNull(TEXT("first person"), Camera)) { return false; }
    TestEqual(TEXT("field of view"), Camera->FieldOfView, 90.f);
    FVector Eye;
    FRotator View;
    PC->GetPlayerViewPoint(Eye, View);
    TestEqual(TEXT("eye at A"), Eye, FVector(2550, 50, 165), .01);
    TestTrue(TEXT("looking north"), View.Equals(FRotator::ZeroRotator, .01));
    return true;
}
#endif
