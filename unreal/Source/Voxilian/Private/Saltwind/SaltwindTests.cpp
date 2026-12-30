#include "SaltwindGame.h"

#if WITH_DEV_AUTOMATION_TESTS
#include "SaltwindFigure.h"
#include "ArrivalAudit.h"
#include "NorthGateSite.h"
#include "VoxelGeometry.h"
#include "Engine/Engine.h"
#include "Engine/World.h"
#include "EngineUtils.h"
#include "Misc/AutomationTest.h"
#include "ProceduralMeshComponent.h"

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FSaltwindSceneTest, "Voxilian.Saltwind.Scene",
    EAutomationTestFlags::ClientContext | EAutomationTestFlags::ProductFilter)

bool FSaltwindSceneTest::RunTest(const FString& Parameters)
{
    UWorld* World = nullptr;
    for (const FWorldContext& Context : GEngine->GetWorldContexts())
    {
        if (Context.WorldType == EWorldType::Game) { World = Context.World(); break; }
    }
    if (!World) { return false; }
    auto* Mode = World->GetAuthGameMode<ASaltwindGameMode>();
    if (!TestNotNull(TEXT("public arrival mode"), Mode)) { return false; }
    TestFalse(TEXT("no local site"), !!TActorIterator<ANorthGateSite>(World));
    const auto* Player = World->GetFirstPlayerController();
    TestTrue(TEXT("arrival HUD"), Player && Cast<ASaltwindHUD>(Player->GetHUD()));
    if (!TestTrue(TEXT("use -ArrivalPaused for the scene test"), Mode->IsReplayPaused())) { return false; }

    const Voxilian::Client::FArrivalAudit Audit;
    if (!TestTrue(TEXT("arrival packets"), Audit.ReadPackets())) { return false; }
    // Interrupt during the load, then restart once while the visitor is
    // present. Restart must tear down the old scene before it starts a clock.
    auto EmptyScene = [&]()
    {
        return !Mode->Recording().Session().Visible() && !Mode->Terrain()
            && !TActorIterator<ASaltwindFigure>(World) && !Mode->Figure(1) && !Mode->Figure(2) && !Mode->Figure(3);
    };
    for (int32 I = 0; I < 20; ++I) { Mode->Step(); }
    TestEqual(TEXT("partial load"), Mode->Recording().Session().StagedChunks(), 80);
    Audit.Observe(TEXT("partial"), Mode->Recording().Session());
    Mode->InterruptReplay();
    Mode->TogglePlayback();
    Mode->Step();
    Audit.Observe(TEXT("stopped"), Mode->Recording().Session());
    if (!TestTrue(TEXT("stopped with empty scene"), EmptyScene() && Mode->IsReplayPaused()
        && Mode->Recording().Status() == Voxilian::Client::EPlayback::Stopped
        && !Mode->Recording().Session().StagedCells() && !Mode->Recording().Session().StagedChunks()))
    {
        return false;
    }
    Mode->RestartReplay();
    for (int32 I = 0; I < 95; ++I) { Mode->Step(); }
    Audit.Observe(TEXT("visit"), Mode->Recording().Session());
    TWeakObjectPtr<const AActor> OldTerrain = Mode->Terrain();
    TWeakObjectPtr<ASaltwindFigure> OldVisitor = Mode->Figure(3);
    TestTrue(TEXT("populated before restart"), OldTerrain.IsValid() && OldVisitor.IsValid());
    Mode->RestartReplay();
    if (!TestTrue(TEXT("no stale actors or ground"), EmptyScene() && !OldTerrain.IsValid() && !OldVisitor.IsValid()
        && Mode->Recording().Tick() == 4200 && Mode->Recording().Session().StagedChunks() == 0))
    {
        return false;
    }

    for (int32 I = 0; I <= 144; ++I)
    {
        if (I) { Mode->Step(); }
        Audit.Observe(FString::Printf(TEXT("T%d"), I), Mode->Recording().Session());
        const auto* State = Mode->Recording().Session().Visible();
        if (I < 49)
        {
            if (State || Mode->Terrain() || !!TActorIterator<ASaltwindFigure>(World)) { return false; }
            continue;
        }
        if (!State || !Mode->Terrain()) { AddError(TEXT("missing published scene")); return false; }
        if (I == 49)
        {
            TInlineComponentArray<UProceduralMeshComponent*> Ground(Mode->Terrain());
            int32 Visible = 0, Shadows = 0;
            for (const auto* Patch : Ground)
            {
                if (Patch->bHiddenInGame)
                {
                    ++Shadows;
                    TestTrue(TEXT("one shadow section"), Patch->GetNumSections() == 1 && Patch->bCastHiddenShadow);
                }
                else { ++Visible; }
                TestTrue(TEXT("bounded shadow footprint"), Patch->GetNumSections() > 0
                    && Patch->Bounds.BoxExtent.X <= 1601. && Patch->Bounds.BoxExtent.Y <= 1601.);
            }
            TestEqual(TEXT("one patch per published cell"), Visible, 49);
            TestTrue(TEXT("shadow patches"), Shadows > 0 && Shadows <= Visible);
        }
        int32 Count = 0;
        for (TActorIterator<ASaltwindFigure> It(World); It; ++It) { ++Count; }
        TestEqual(TEXT("one figure per person"), Count, State->Entities.Num());
        for (const auto& Row : State->Entities)
        {
            const ASaltwindFigure* Figure = Mode->Figure(Row.Key);
            const FVector Position = Voxilian::ToUnreal(FVector(Row.Value.Pos) / 1000.);
            if (!Figure || !Figure->GetActorLocation().Equals(Position, .01))
            {
                AddError(FString::Printf(TEXT("missing or misplaced handle %u at step %d"), Row.Key, I));
                return false;
            }
        }
        TestEqual(TEXT("items are private"), State->Inventory.Num(), I >= 69 ? 2 : 0);
    }
    TestTrue(TEXT("finished"), Mode->Recording().Status() == Voxilian::Client::EPlayback::Complete);
    Mode->InterruptReplay();
    Audit.Observe(TEXT("left"), Mode->Recording().Session());
    TestTrue(TEXT("can leave a completed scene"), EmptyScene());
    Mode->RestartReplay();
    TestTrue(TEXT("can start again"), EmptyScene() && Mode->Recording().Tick() == 4200
        && Mode->Recording().Consumed() == 55 && Mode->Recording().Session().StagedChunks() == 0);
    return true;
}
#endif
