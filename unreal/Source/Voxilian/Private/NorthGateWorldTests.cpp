#include "NorthGateWorld.h"

#if WITH_DEV_AUTOMATION_TESTS && WITH_EDITOR
#include "Misc/AutomationTest.h"
#include "Misc/FileHelper.h"
#include "Misc/Paths.h"

namespace Voxilian
{
IMPLEMENT_SIMPLE_AUTOMATION_TEST(FNorthGateDataTest, "Voxilian.Runtime.NorthGateData",
    EAutomationTestFlags::EditorContext | EAutomationTestFlags::ProductFilter)

bool FNorthGateDataTest::RunTest(const FString& Parameters)
{
    FNorthGateWorld Map;
    FString Error;
    TestEqual(TEXT("unloaded is unknown"), Map.MaterialAt({0, 0, 0}), INDEX_NONE);
    if (!Map.Load(Error))
    {
        AddError(Error);
        return false;
    }
    TestTrue(TEXT("geometry"), !Map.GetBoxes().IsEmpty());
    TestEqual(TEXT("approach"), Map.MaterialAt({0, 0, -26}), 0);
    TestEqual(TEXT("floor"), Map.MaterialAt({7, -1, -31}), 9);
    TestEqual(TEXT("bench"), Map.MaterialAt({10, 0, -31}), 9);
    TestEqual(TEXT("window"), Map.MaterialAt({11, 1, -31}), 0);
    TestEqual(TEXT("roof"), Map.MaterialAt({7, 4, -31}), 31);
    TestTrue(TEXT("inclusive minimum"), Map.MaterialAt({-576, -1, -256}) > 0);
    TestTrue(TEXT("last voxel"), Map.MaterialAt({575, 14, 255}) >= 0);
    for (FIntVector Outside : {FIntVector(-577,0,0), FIntVector(576,0,0), FIntVector(0,0,256),
        FIntVector(0,0,-257), FIntVector(0,-2,0), FIntVector(0,15,0)})
    {
        TestEqual(TEXT("outside is unknown"), Map.MaterialAt(Outside), INDEX_NONE);
    }

    const FString Path = FPaths::ProjectContentDir() / TEXT("WorldData/NorthGate.vxw");
    FNorthGateWorld Invalid;
    TestFalse(TEXT("missing"), Invalid.LoadSnapshot(Path + TEXT(".missing"), {}, {}, Error));
    TestFalse(TEXT("wrong pin"), Invalid.LoadSnapshot(Path, TEXT("stale"), {}, Error));
    FString Text;
    if (!TestTrue(TEXT("fixture"), FFileHelper::LoadFileToString(Text, *Path))) { return false; }
    TestFalse(TEXT("changed draft"), Invalid.Decode(Text, TEXT("stale"), Error));
    TestFalse(TEXT("truncated"), Invalid.Decode(Text.Left(100), {}, Error));
    auto Reject = [&](const TCHAR* From, const TCHAR* To)
    {
        const FString Bad = Text.Replace(From, To, ESearchCase::CaseSensitive);
        TestFalse(TEXT("mutated fixture"), Bad.Equals(Text));
        TestFalse(FString(TEXT("reject ")) + To, Invalid.Decode(Bad, {}, Error));
        TestTrue(TEXT("no partial load"), Invalid.GetBoxes().IsEmpty());
    };
    Reject(TEXT("\"format\":1"), TEXT("\"format\":2"));
    Reject(TEXT("\"world_version\":1"), TEXT("\"world_version\":2"));
    Reject(TEXT("classic"), TEXT("procedural"));
    Reject(TEXT("north_gate.json"), TEXT("saltwind.json"));
    Reject(TEXT("world.toml"), TEXT("missing.toml"));
    Reject(TEXT("seed/world/atlas.toml"), TEXT("seed/world/../atlas.toml"));
    Reject(TEXT("\"min\":[-576"), TEXT("\"min\":[-575"));
    Reject(TEXT("\"planks\""), TEXT("\"stone\""));
    Reject(TEXT("\"boxes\":["), TEXT("\"boxes\":[[32,0,0,0,1,1,1],"));
    Reject(TEXT("\"boxes\":["), TEXT("\"boxes\":[[1,0.5,0,0,1,1,1],"));
    Reject(TEXT("\"boxes\":["), TEXT("\"boxes\":[[1,0,0,0,577,1,1],"));
    Reject(TEXT("\"boxes\":["), TEXT("\"boxes\":[[1,0,-1,0,1,0,1],"));
    TestFalse(TEXT("missing floor"), Invalid.Decode(Text.Left(Text.Find(TEXT("\"boxes\":[")))
        + TEXT("\"boxes\":[[1,0,0,0,1,1,1]]}"), {}, Error));
    return true;
}
}
#endif
