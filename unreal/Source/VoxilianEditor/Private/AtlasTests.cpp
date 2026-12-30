#include "AtlasDocument.h"
#include "AtlasPlan.h"
#include "AtlasRelief.h"
#include "AtlasScene.h"
#include "NorthGateSite.h"
#include "Components/InstancedStaticMeshComponent.h"
#include "Components/LineBatchComponent.h"
#include "Editor.h"
#include "Engine/BookMark.h"
#include "Engine/StaticMesh.h"
#include "Engine/StaticMeshActor.h"
#include "Engine/World.h"
#include "GameFramework/WorldSettings.h"
#include "HAL/FileManager.h"
#include "Misc/AutomationTest.h"
#include "Misc/FileHelper.h"
#include "Misc/Paths.h"
#include "Misc/ScopeExit.h"

#if WITH_DEV_AUTOMATION_TESTS

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FVoxilianCoordinates, "Voxilian.Atlas.Coordinates",
    EAutomationTestFlags::EditorContext | EAutomationTestFlags::ProductFilter)

bool FVoxilianCoordinates::RunTest(const FString& Parameters)
{
    using namespace Voxilian;
    TestEqual(TEXT("north"), ToUnreal(FVector(0, 0, -1)), FVector(100, 0, 0));
    TestEqual(TEXT("east"), ToUnreal(FVector(1, 0, 0)), FVector(0, 100, 0));
    TestEqual(TEXT("floor"), ToUnreal(FVector(0, -1, 0)), FVector(0, 0, -100));
    const FVector P(-33, 7, -510);
    TestEqual(TEXT("round trip"), FromUnreal(ToUnreal(P)), P);
    return true;
}

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FVoxilianBookmarks, "Voxilian.Atlas.Bookmarks",
    EAutomationTestFlags::EditorContext | EAutomationTestFlags::ProductFilter)

bool FVoxilianBookmarks::RunTest(const FString& Parameters)
{
    using namespace Voxilian;
    UWorld* Map = LoadObject<UWorld>(nullptr, TEXT("/Game/Maps/NorthGate.NorthGate"));
    if (!TestNotNull(TEXT("North Gate level"), Map)) { return false; }
    const auto& Bookmarks = Map->GetWorldSettings()->GetBookmarks();
    FAtlasDocument Doc;
    if (!Doc.Open(FAtlasDocument::DraftDir() / TEXT("north_gate.json")))
    {
        AddError(Doc.Status);
        return false;
    }

    // The first four draft pins are the walkthrough stops in order.
    // Native bookmark slots 1–4 use the same eye height at square centres.
    const FRotator Views[] = {{0, 0, 0}, {0, 90, 0}, {-6, 90, 0}, {-6, -90, 0}};
    int32 Index = 0;
    for (const FItem& Item : Doc.Atlas.Items)
    {
        if (!Item.IsPin()) { continue; }
        const int32 Slot = Index + 1;
        const UBookMark* Mark = Bookmarks.IsValidIndex(Slot) ? Cast<UBookMark>(Bookmarks[Slot]) : nullptr;
        if (!TestNotNull(FString::Printf(TEXT("Bookmark %d for %s"), Slot, *Item.Name), Mark)) { return false; }
        const FVector Eye = ToUnreal(FVector(Item.Min) + FVector(.5, 1.65, .5));
        TestEqual(Item.Name + TEXT(" eye"), Mark->Location, Eye, .01);
        TestTrue(Item.Name + TEXT(" direction"), Mark->Rotation.Equals(Views[Index], .01));
        if (++Index == UE_ARRAY_COUNT(Views)) { return true; }
    }
    AddError(TEXT("Missing North Gate reference pins"));
    return false;
}

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FVoxilianDraftTest, "Voxilian.Atlas.Draft",
    EAutomationTestFlags::EditorContext | EAutomationTestFlags::ProductFilter)

bool FVoxilianDraftTest::RunTest(const FString& Parameters)
{
    using namespace Voxilian;
    const FString Dir = FPaths::ProjectSavedDir() / TEXT("WorldBuilder") / FGuid::NewGuid().ToString();
    IFileManager::Get().MakeDirectory(*Dir, true);
    ON_SCOPE_EXIT { IFileManager::Get().DeleteDirectory(*Dir, false, true); };
    const FString File = Dir / (FGuid::NewGuid().ToString() + TEXT(".json"));
    const FString Blank = FAtlas::Serialize({});
    FFileHelper::SaveStringToFile(Blank, *File);
    FAtlasDocument Doc;
    if (!Doc.Open(File))
    {
        AddError(Doc.Status);
        return false;
    }
    TestTrue(TEXT("imported terrain"), !Doc.Atlas.Blocks.IsEmpty());
    TestEqual(TEXT("materials"), Doc.Atlas.Materials.Num(), 32);
    TestEqual(TEXT("bounds"), Doc.Atlas.Min, FIntVector(-576, -1, -256));
    TestTrue(TEXT("real markers"), Doc.Atlas.Markers.Num() >= 22);
    const FItem Wall{TEXT("Wall"), TEXT("stone"), {}, FIntVector(6,0,-31), FIntVector(7,3,-30)};
    const FItem Pin{TEXT("Wegweiser"), {}, TEXT("Südtor \"Torf\"\nA\\B"), FIntVector(0,0,26), FIntVector(1,1,27), 9, -3};
    if (!Doc.Apply({Wall, Pin}))
    {
        AddError(Doc.Status);
        return false;
    }
    TestTrue(TEXT("editing is dirty"), Doc.IsDirty());
    TestEqual(TEXT("quoted UTF-8 note"), Doc.Atlas.Items.Last().Note, Pin.Note);
    TestEqual(TEXT("radius retained"), Doc.Atlas.Items.Last().Radius, 9);
    TestEqual(TEXT("negative relief retained"), Doc.Atlas.Items.Last().Rise, -3);
    FAtlasDocument Other;
    const auto FindLocalBackup = [&]()
    {
        const auto Files = Other.Backups();
        const FString* Match = Files.FindByPredicate([&](const FString& Path)
        {
            return FPaths::GetCleanFilename(Path).StartsWith(FPaths::GetBaseFilename(File) + TEXT("."));
        });
        return Match ? *Match : FString();
    };
    TestFalse(TEXT("unsaved edit has recovery file"), FindLocalBackup().IsEmpty());
    TestTrue(TEXT("undo"), Doc.Step(false) && !Doc.IsDirty() && Doc.Atlas.Items.IsEmpty());
    TestTrue(TEXT("undo to clean clears backup"), FindLocalBackup().IsEmpty());
    TestTrue(TEXT("redo"), Doc.Step(true) && Doc.IsDirty() && Doc.Atlas.Items.Num() == 2);
    FItem Invalid = Wall;
    Invalid.Min = FIntVector(0);
    Invalid.Max = FIntVector(1);
    TestFalse(TEXT("blocking home rejected"), Doc.Apply({Invalid}));
    TestEqual(TEXT("rejection keeps last preview"), Doc.Atlas.Items.Num(), 2);
    TestFalse(TEXT("cannot recover over existing file"), Other.Restore(FindLocalBackup(), File));
    TestTrue(TEXT("restore to a separate file"), Other.Restore(FindLocalBackup(), Dir / TEXT("restored.json")));
    TestTrue(TEXT("recovered current edit"), Other.Atlas.Items.Num() == 2 && Other.Atlas.Items.Last().Note == Pin.Note);
    TestTrue(TEXT("recovered backup retired"), FindLocalBackup().IsEmpty());
    TestTrue(TEXT("save"), Doc.Save(File) && !Doc.IsDirty());
    TestTrue(TEXT("reload"), Doc.Open(File) && Doc.Atlas.Items.Num() == 2);
    FItem Renamed = Pin;
    Renamed.Name = TEXT("wegweiser");
    FItem Updated = Pin;
    Updated.Note = TEXT("südtor \"Torf\"\nA\\B");
    TestFalse(TEXT("pin names preserve case"), Renamed == Pin);
    TestFalse(TEXT("pin notes preserve case"), Updated == Pin);
    TestTrue(TEXT("case changes are edits"), Doc.Apply({Wall, Renamed}) && Doc.IsDirty() &&
        Doc.Atlas.Items.Last().Name.Equals(Renamed.Name));
    TestTrue(TEXT("undo case change"), Doc.Step(false) && !Doc.IsDirty());
    const FString External = FAtlas::Serialize({Wall, Updated});
    FFileHelper::SaveStringToFile(External, *File, FFileHelper::EEncodingOptions::ForceUTF8WithoutBOM);
    TestFalse(TEXT("external capitalization change blocks save"), Doc.Save(File));
    FString OnDisk;
    TestTrue(TEXT("remote note preserved"), FFileHelper::LoadFileToString(OnDisk, *File) && OnDisk.Equals(External));
    FFileHelper::SaveStringToFile(Blank, *File);
    TestFalse(TEXT("conflicting save refused"), Doc.Save(File));
    TestTrue(TEXT("save copy"), Doc.Save(Dir / TEXT("copy.json")));
    TestFalse(TEXT("no clobber on save copy"), Doc.Save(File));
    FString Unchanged;
    FFileHelper::LoadFileToString(Unchanged, *File);
    TestEqual(TEXT("external changes preserved"), Unchanged, Blank);
    TestTrue(TEXT("real server route check"), Doc.Check(false));
    return true;
}

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FVoxilianPlanTest, "Voxilian.Atlas.Plan",
    EAutomationTestFlags::EditorContext | EAutomationTestFlags::ProductFilter)

bool FVoxilianPlanTest::RunTest(const FString& Parameters)
{
    using namespace Voxilian;
    FPlan Plan;
    auto& A = Plan.Document.Atlas;
    A.Min = FIntVector(-576, -1, -256);
    A.Max = FIntVector(576, 15, 256);
    A.Materials = {TEXT("air"), TEXT("grass"), TEXT("stone"), TEXT("shingle")};
    A.Blocks = {
        {FIntVector(-10,-1,-10), FIntVector(2,0,2), 1},
        {FIntVector(-4,0,-6), FIntVector(-1,3,-4), 2},
        {FIntVector(-4,3,-6), FIntVector(0,4,-3), 3}
    };
    A.Items = {
        {TEXT("Wall"), TEXT("stone"), {}, A.Blocks[1].Min, A.Blocks[1].Max},
        {TEXT("Roof"), TEXT("shingle"), {}, A.Blocks[2].Min, A.Blocks[2].Max},
        {TEXT("Pin"), {}, {}, FIntVector(-2,0,-4), FIntVector(-1,1,-3)}
    };
    TestEqual(TEXT("pick topmost at min"), Plan.Pick({-4,-6}), 1);
    TestEqual(TEXT("pin is selectable"), Plan.Pick({-2,-4}), 2);
    TestEqual(TEXT("exclusive east edge"), Plan.Pick({0,-6}), INDEX_NONE);
    TestEqual(TEXT("exclusive south edge"), Plan.Pick({-3,-3}), INDEX_NONE);
    Plan.Selected = 0;
    TestTrue(TEXT("move active item under a roof"), Plan.CanMove({-4,-6}));
    TestFalse(TEXT("outside active footprint"), Plan.CanMove({-1,-6}));
    TestEqual(TEXT("click edge of visible pin"), Plan.Pointer({-3.5,-4.5}, 2.), FIntPoint(-2,-4));
    Plan.Tool = ETool::Box;
    TestEqual(TEXT("brush never snaps to a pin"), Plan.Pointer({-3.5,-4.5}, 2.), FIntPoint(-4,-5));
    Plan.Tool = ETool::Select;
    Plan.Cursor = FIntPoint(-3,-6);
    TestTrue(TEXT("blocked under roof"), Plan.Inspect().Contains(TEXT("blocked")));
    Plan.bCollision = true;
    TestTrue(TEXT("actual blocking material"), Plan.Inspect().StartsWith(TEXT("stone")));
    Plan.Cursor = FIntPoint(-1,-6);
    TestTrue(TEXT("open under eaves"), Plan.Inspect().StartsWith(TEXT("grass")) && !Plan.Inspect().Contains(TEXT("blocked")));
    Plan.Width = 1216;
    const FVector2D Size(940, 260);
    TestTrue(TEXT("whole atlas fits"), Plan.Scale(Size) * 512 <= Size.Y && Plan.Scale(Size) * 1152 <= Size.X);
    return true;
}

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FVoxilianSceneTest, "Voxilian.Atlas.Scene",
    EAutomationTestFlags::EditorContext | EAutomationTestFlags::ProductFilter)

bool FVoxilianSceneTest::RunTest(const FString& Parameters)
{
    using namespace Voxilian;
    UWorld* World = GEditor->GetEditorWorldContext().World();
    if (!TestNotNull(TEXT("editor level"), World)) { return false; }
    const bool bDirty = World->GetPackage()->IsDirty();
    FAtlas A;
    A.Materials = {TEXT("air"), TEXT("grass"), TEXT("stone")};
    A.Blocks = {
        {FIntVector(-10,-1,-10), FIntVector(2,0,2), 1},
        {FIntVector(-4,0,-6), FIntVector(-1,3,-4), 2}
    };
    FAtlasScene Scene;
    ON_SCOPE_EXIT { Scene.Clear(); };
    Scene.bSurfaces = false;
    Scene.bFloor = false;
    if (!Scene.Refresh(A) || !TestNotNull(TEXT("preview"), Scene.GetActor())) { return false; }
    AActor* Actor = Scene.GetActor();
    TestTrue(TEXT("transient, editor-only"), Actor->HasAnyFlags(RF_Transient) && Actor->bIsEditorOnlyActor);
    TInlineComponentArray<UInstancedStaticMeshComponent*> Meshes(Actor);
    if (!TestEqual(TEXT("hidden floor"), Meshes.Num(), 1)) { return false; }
    TestEqual(TEXT("one box"), Meshes[0]->GetInstanceCount(), 1);
    TestFalse(TEXT("no preview collision"), Meshes[0]->IsCollisionEnabled());
    FTransform T;
    if (!Meshes[0]->GetInstanceTransform(0, T, true)) { return false; }
    TestEqual(TEXT("centred voxel box"), T.GetLocation(), FVector(500,-250,150));
    TestEqual(TEXT("north, east, up sizes"), T.GetScale3D(), FVector(2,3,3));
    Scene.bVisible = false;
    TestTrue(TEXT("hide"), Scene.Refresh(A) && !Scene.GetActor());
    TestEqual(TEXT("map dirty state preserved"), World->GetPackage()->IsDirty(), bDirty);
    return true;
}

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FVoxilianSiteTest, "Voxilian.Atlas.Site",
    EAutomationTestFlags::EditorContext | EAutomationTestFlags::ProductFilter)

bool FVoxilianSiteTest::RunTest(const FString& Parameters)
{
    using namespace Voxilian;
    UWorld* World = GEditor->GetEditorWorldContext().World();
    if (!TestNotNull(TEXT("editor level"), World)) { return false; }
    const bool bDirty = World->GetPackage()->IsDirty();
    FActorSpawnParameters Spawn;
    Spawn.ObjectFlags = RF_Transient;
    Spawn.bCreateActorPackage = false;
    Spawn.bTemporaryEditorActor = true;
    auto* Site = World->SpawnActor<ANorthGateSite>(Spawn);
    auto* Part = World->SpawnActor<AStaticMeshActor>(Spawn);
    ON_SCOPE_EXIT
    {
        if (Part) { World->DestroyActor(Part, false, false); }
        if (Site) { World->DestroyActor(Site, false, false); }
    };
    if (!Site || !Part) { return false; }
    Part->GetStaticMeshComponent()->SetStaticMesh(LoadObject<UStaticMesh>(nullptr, TEXT("/Engine/BasicShapes/Cube.Cube")));
    Site->SiteMin = {-1, -1, -2};
    Site->SiteMax = {2, 1, 1};
    Site->Pieces.Add(Part);
    Site->SnapshotHash = TEXT("fixture");
    if (!TestTrue(TEXT("authored site"), Site->HasGeometry())) { return false; }

    TSet<FIntVector> Covered;
    int32 Slabs = 0;
    SplitAtSite(Site, {-3, -2, -3}, {3, 2, 3}, [&](FIntVector A, FIntVector B, bool bInside)
    {
        ++Slabs;
        TestTrue(TEXT("positive span"), A.X < B.X && A.Y < B.Y && A.Z < B.Z);
        for (int32 X = A.X; X < B.X; ++X)
        for (int32 Y = A.Y; Y < B.Y; ++Y)
        for (int32 Z = A.Z; Z < B.Z; ++Z)
        {
            const FIntVector P(X, Y, Z);
            TestFalse(TEXT("no overlapping fragments"), Covered.Contains(P));
            Covered.Add(P);
            TestEqual(TEXT("half-open bounds"), bInside,
                X >= -1 && X < 2 && Y >= -1 && Y < 1 && Z >= -2 && Z < 1);
        }
    });
    TestEqual(TEXT("intersection plus six slabs"), Slabs, 7);
    TestEqual(TEXT("no gaps"), Covered.Num(), 6 * 4 * 6);

    FAtlas A;
    A.Materials = {TEXT("air"), TEXT("stone")};
    A.Blocks = {{FIntVector(-2,0,-1), FIntVector(2,1,1), 1}};
    FAtlasScene Scene;
    ON_SCOPE_EXIT { Scene.Clear(); };
    Scene.bSurfaces = false;
    if (!Scene.Refresh(A) || !Scene.GetActor()) { return false; }
    const auto* Lines = Scene.GetActor()->FindComponentByClass<ULineBatchComponent>();
    const auto* Boxes = Scene.GetActor()->FindComponentByClass<UInstancedStaticMeshComponent>();
    if (!TestNotNull(TEXT("inside guides"), Lines) || !TestNotNull(TEXT("outside solids"), Boxes)) { return false; }
    TestEqual(TEXT("one wire box"), Lines->BatchedLines.Num(), 12);
    TestFalse(TEXT("guides have no collision"), Lines->IsCollisionEnabled());
    TestEqual(TEXT("outside fragment"), Boxes->GetInstanceCount(), 1);
    Scene.bVisible = false;
    TestTrue(TEXT("hide atlas only"), Scene.Refresh(A) && !Scene.GetActor() && IsValid(Part));
    TestEqual(TEXT("preview stays transient"), World->GetPackage()->IsDirty(), bDirty);
    return true;
}

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FVoxilianReliefTest, "Voxilian.Atlas.Relief",
    EAutomationTestFlags::EditorContext | EAutomationTestFlags::ProductFilter)

bool FVoxilianReliefTest::RunTest(const FString& Parameters)
{
    using namespace Voxilian;
    const FItem Knoll{TEXT("Hill"), {}, {}, FIntVector(-31,0,-53), FIntVector(-30,1,-52), 22, 7};
    FItem Hollow = Knoll;
    Hollow.Rise = -7;
    const int32 At = (Relief::North + 1) * (Knoll.Min.X - Relief::WestEdge) + 336;
    auto Data = Relief::Heights({Knoll});
    TestEqual(TEXT("heightmap dimensions"), Data.Num(), 568*631);
    TestTrue(TEXT("metres in the north-west"), FMath::Abs(int32(Data[At]) - (32768 + 7*128)) < 2);
    TestEqual(TEXT("outside radius"), int32(Data[At+22]), 32768);
    TestEqual(TEXT("opposite longitude"), int32(Data[At-105]), 32768);
    TestTrue(TEXT("hollow"), Relief::Heights({Hollow})[At] < 32768);
    Data = Relief::Heights({Knoll, Hollow});
    TestFalse(TEXT("equal rises cancel"), Data.ContainsByPredicate([](uint16 V) { return V != 32768; }));
    return true;
}
#endif
