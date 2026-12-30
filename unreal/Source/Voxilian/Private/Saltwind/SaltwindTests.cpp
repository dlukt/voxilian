#include "SaltwindGame.h"

#if WITH_DEV_AUTOMATION_TESTS
#include "SaltwindFigure.h"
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
    if (!TestTrue(TEXT("use -ArrivalPaused for the scene test"), Mode->IsStopped())) { return false; }

    for (int32 I = 0; I <= 144; ++I)
    {
        if (I) { Mode->Step(); }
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
    return true;
}
#endif
