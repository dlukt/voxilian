#include "NorthGateGame.h"

#if WITH_DEV_AUTOMATION_TESTS
#include "NorthGateSite.h"
#include "VoxelGeometry.h"
#include "Camera/CameraComponent.h"
#include "Components/InstancedStaticMeshComponent.h"
#include "Engine/Engine.h"
#include "Engine/StaticMeshActor.h"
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

    TActorIterator<ANorthGateSite> Sites(World);
    if (!TestTrue(TEXT("saved site"), !!Sites)) { return false; }
    const ANorthGateSite* Site = *Sites;
    ++Sites;
    TestTrue(TEXT("one site"), !Sites);
    TestTrue(TEXT("placed geometry"), Site->HasGeometry() && Site->Pieces.Num() == 113);
    TestEqual(TEXT("matching revision"), Site->SnapshotHash, Mode->GetTerrain().GetRevision());
    TArray<FBox> Visuals;
    for (const AStaticMeshActor* Piece : Site->Pieces)
    {
        if (!TestNotNull(TEXT("piece"), Piece)) { return false; }
        TestFalse(TEXT("piece visible in play"), Piece->IsHidden());
        TestFalse(TEXT("movement belongs to the world"), Piece->GetStaticMeshComponent()->IsCollisionEnabled());
        Visuals.Add(Piece->GetStaticMeshComponent()->Bounds.GetBox());
    }

    // Broad-phase check of every cell centre. A gap under the bench is
    // intentional. Detect the seat as well as solid walls and post bases.
    for (int32 X = 0; X < 14; ++X)
    for (int32 Z = -36; Z < -26; ++Z)
    {
        const FVector Centre = Voxilian::ToUnreal(FVector(X + .5, 0, Z + .5));
        bool bGround = false;
        bool bObstacle = false;
        for (const FBox& Box : Visuals)
        {
            if (!Box.IsInsideXY(Centre)) { continue; }
            bGround |= Box.Min.Z <= 1. && Box.Max.Z >= -1.;
            bObstacle |= Box.Min.Z < 190. && Box.Max.Z > 20.;
        }
        const FIntVector Cell(X, 0, Z);
        TestTrue(TEXT("ground at ") + Cell.ToString(), bGround);
        TestEqual(TEXT("visible blocker at ") + Cell.ToString(), bObstacle, Mode->GetTerrain().MaterialAt(Cell) > 0);
    }

    // The full server snapshot is still present. Only its drawing is cut.
    int32 Drawn = 0;
    const FBox SiteBox(FVector(2600, 0, -100), FVector(3600, 1400, 700));
    for (TActorIterator<AActor> It(World); It; ++It)
    {
        TInlineComponentArray<UInstancedStaticMeshComponent*> Components(*It);
        for (auto* Mesh : Components)
        {
            if (!Mesh->ComponentHasTag(TEXT("Voxilian.Voxel"))) { continue; }
            for (int32 I = 0; I < Mesh->GetInstanceCount(); ++I)
            {
                FTransform T;
                if (!Mesh->GetInstanceTransform(I, T, true)) { return false; }
                const FBox Box = FBox::BuildAABB(T.GetLocation(), T.GetScale3D() * 50.);
                if (SiteBox.ExpandBy(-.01).Intersect(Box))
                {
                    AddError(FString::Printf(TEXT("Voxel drawn through the site at %s"), *T.GetLocation().ToString()));
                    return false;
                }
                ++Drawn;
            }
        }
    }
    TestEqual(TEXT("drawing around the site"), Drawn, Mode->GetTerrain().GetBoxes().Num() - 19);
    TestEqual(TEXT("pass between posts"), Mode->GetTerrain().MaterialAt({4, 0, -31}), 0);
    TestEqual(TEXT("stop at the bench"), Mode->GetTerrain().MaterialAt({10, 0, -31}), 9);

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
