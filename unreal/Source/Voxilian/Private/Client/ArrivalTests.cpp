#include "ArrivalReplay.h"

#if WITH_DEV_AUTOMATION_TESTS && WITH_EDITOR
#include "Misc/AutomationTest.h"
#include "World/WorldV1.h"

namespace Voxilian::Client
{
namespace
{
bool Feed(FClientSession& Session, TConstArrayView<uint8> Bytes)
{
    return Session.Accept(Bytes, Bytes[0] < 200 ? Wire::EDirection::ClientToServer : Wire::EDirection::ServerToClient);
}
}

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FArrivalBaselineTest, "Voxilian.Runtime.Arrival.Baseline",
    EAutomationTestFlags::EditorContext | EAutomationTestFlags::ProductFilter)

bool FArrivalBaselineTest::RunTest(const FString& Parameters)
{
    const auto Frames = ReadArrival();
    if (!TestEqual(TEXT("recorded frames"), Frames.Num(), 303)) { return false; }
    FClientSession Session;
    for (int32 I = 0; I <= 250; ++I)
    {
        if (!Feed(Session, Frames[I]) || Session.Visible())
        {
            AddError(FString::Printf(TEXT("invalid or visible baseline at line %d"), I + 1));
            return false;
        }
    }
    TestTrue(TEXT("waiting for world ready"), Session.Phase() == EPhase::Staging);
    TestEqual(TEXT("cells"), Session.StagedCells(), 49);
    TestEqual(TEXT("chunks"), Session.StagedChunks(), 196);
    if (!Feed(Session, Frames[251]) || !Session.Visible()) { return false; }
    const FWorldState& World = *Session.Visible();
    TestTrue(TEXT("playing"), Session.Phase() == EPhase::Playing);
    TestEqual(TEXT("ready tick"), Session.ServerTick(), 4249u);
    TestEqual(TEXT("published cells"), World.Cells.Num(), 49);
    TestEqual(TEXT("published chunks"), World.Chunks.Num(), 196);
    TestEqual(TEXT("selected character"), World.Name, FString(TEXT("Mira")));
    TestEqual(TEXT("level"), int32(World.Level), 20);
    const auto* Player = World.Entities.Find(1);
    const auto* Vendor = World.Entities.Find(2);
    TestTrue(TEXT("owner at spawn"), Player && Player->Kind == 1 && Player->Pos == FIntVector::ZeroValue);
    TestTrue(TEXT("fletcher"), Vendor && Vendor->Proto == 2022 && Vendor->Pos == FIntVector(2000, 0, -2000));
    const auto* Shop = World.Shops.Find(2);
    TestTrue(TEXT("fletcher offer"), Shop && Shop->Num() == 1 && (*Shop)[0].Listing == 2201
        && (*Shop)[0].Price == 200 && (*Shop)[0].Qty == 20);
    TestTrue(TEXT("no private items before 211"), World.Inventory.IsEmpty());
    TestEqual(TEXT("no draft bench"), World.MaterialAt({10, 0, -31}), 0);
    TestEqual(TEXT("no draft posts"), World.MaterialAt({4, 0, -35}), 0);
    TestEqual(TEXT("outside coverage"), World.MaterialAt({128, 0, 0}), -1);
    return true;
}

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FArrivalRejectTest, "Voxilian.Runtime.Arrival.Reject",
    EAutomationTestFlags::EditorContext | EAutomationTestFlags::ProductFilter)

bool FArrivalRejectTest::RunTest(const FString& Parameters)
{
    const auto Frames = ReadArrival();
    if (Frames.Num() != 303) { return false; }
    const auto Reject = [&](int32 Index, int32 At, uint8 Xor)
    {
        FClientSession Session;
        for (int32 I = 0; I < Index; ++I)
        {
            if (!Feed(Session, Frames[I])) { return false; }
        }
        auto Bad = Frames[Index];
        if (!Bad.IsValidIndex(At)) { return false; }
        Bad[At] ^= Xor;
        return !Feed(Session, Bad) && !Session.Visible() && !Session.StagedCells() && !Session.StagedChunks()
            && Session.Phase() == EPhase::Closed;
    };
    TestTrue(TEXT("skipped client sequence"), Reject(3, 4, 1));
    TestTrue(TEXT("skipped server sequence"), Reject(5, 4, 1));
    TestTrue(TEXT("invalid selected slot"), Reject(3, 12, 2));
    TestTrue(TEXT("wrong character result"), Reject(4, 12, 1));
    TestTrue(TEXT("duplicate cell"), Reject(6, 16, 3));
    TestTrue(TEXT("wrong owner kind"), Reject(29, 28, 2));
    TestTrue(TEXT("wrong owner cell"), Reject(29, 34, 1));
    TestTrue(TEXT("unknown vendor"), Reject(54, 12, 1));
    TestTrue(TEXT("wrong cell for fragment"), Reject(55, 16, 1));
    TestTrue(TEXT("wrong chunk order"), Reject(55, 20, 1));
    TestTrue(TEXT("bad compression version"), Reject(55, 30, 1));
    TestTrue(TEXT("duplicate entity"), Reject(253, 12, 1));
    TestTrue(TEXT("item overlaps owner"), Reject(254, 16, 5));
    TestTrue(TEXT("zero quantity"), Reject(254, 22, 1));
    TestTrue(TEXT("duplicate item"), Reject(254, 41, 1));
    TestTrue(TEXT("move unknown handle"), Reject(255, 12, 4));
    TestTrue(TEXT("remove owner"), Reject(302, 12, 2));
    FClientSession Early;
    for (int32 I = 0; I < 250; ++I) { if (!Feed(Early, Frames[I])) { return false; } }
    auto Ready = Frames[251];
    Ready[4] = Frames[250][4];
    TestFalse(TEXT("ready with one missing chunk"), Feed(Early, Ready));
    TestTrue(TEXT("discard incomplete world"), Early.Phase() == EPhase::Closed && !Early.Visible());
    return true;
}

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FArrivalCoverageTest, "Voxilian.Runtime.Arrival.Coverage",
    EAutomationTestFlags::EditorContext | EAutomationTestFlags::ProductFilter)

bool FArrivalCoverageTest::RunTest(const FString& Parameters)
{
    const auto Mainland = WorldV1::Coverage({-6, 0});
    const auto Vaults = WorldV1::Coverage({-7, 0});
    TestTrue(TEXT("mainland edge"), Mainland.Num() == 28 && Mainland[0] == FIntPoint(-6, -3));
    TestTrue(TEXT("vault edge"), Vaults.Num() == 28 && Vaults.Last() == FIntPoint(-7, 3));
    TestTrue(TEXT("upper edge rounded to mm"), WorldV1::ContainsMM({-1, 0}, {0, 0, 32000}));
    TestFalse(TEXT("beyond edge"), WorldV1::ContainsMM({-1, 0}, {1, 0, 32000}));
    TestFalse(TEXT("no arithmetic wrap"), WorldV1::ContainsMM({MIN_int32, MAX_int32}, {0, 0, 0}));

    // A procedural baseline publishes the same cells without 218 packets.
    auto Frames = ReadArrival();
    if (Frames.Num() != 303 || Frames[0].Num() != 39) { return false; }
    Frames[0][26] = 1;
    Frames[0][34] = 128;
    FClientSession Session;
    for (int32 I = 0; I <= 54; ++I) { if (!Feed(Session, Frames[I])) { return false; } }
    TestTrue(TEXT("still private"), !Session.Visible() && !Session.StagedChunks());
    Frames[251][4] = Frames[55][4];
    if (!Feed(Session, Frames[251]) || !Session.Visible()) { return false; }
    const auto* Example = Session.Visible()->Chunks.Find(FIntPoint(-4, -3));
    TestTrue(TEXT("high seed reaches generator"), Example && *Example == WorldV1::GenerateChunk({-2, -2}, 2, 1ull << 63));
    return true;
}

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FArrivalPlaybackTest, "Voxilian.Runtime.Arrival.Playback",
    EAutomationTestFlags::EditorContext | EAutomationTestFlags::ProductFilter)

bool FArrivalPlaybackTest::RunTest(const FString& Parameters)
{
    FArrivalReplay Replay;
    if (!Replay.Start()) { return false; }
    for (int32 I = 0; I <= 144; ++I)
    {
        if (I && !Replay.Advance())
        {
            AddError(FString::Printf(TEXT("replay stopped on step %d"), I));
            return false;
        }
        const auto* World = Replay.Session().Visible();
        TestEqual(TEXT("fixed recording clock"), Replay.Tick(), uint32(4200 + I));
        if (I < 49)
        {
            TestTrue(TEXT("nothing published"), !World);
            TestEqual(TEXT("one cell per tick"), Replay.Session().StagedChunks(), I * 4);
            continue;
        }
        if (!World) { return false; }
        const bool bVisiting = I >= 69 && I < 144;
        TestEqual(TEXT("visible actors"), World->Entities.Num(), bVisiting ? 3 : 2);
        const auto* Visitor = World->Entities.Find(3);
        if (bVisiting)
        {
            const int32 Step = FMath::Clamp(I - 79, 0, 44);
            TestTrue(TEXT("visitor position"), Visitor && Visitor->Kind == 1
                && Visitor->Pos == FIntVector(-3850 + Step * 175, 0, -4500));
        }
        TestEqual(TEXT("private item handles"), World->Inventory.Num(), I >= 69 ? 2 : 0);
        if (I >= 69)
        {
            const auto* Hand = World->Inventory.Find(4);
            const auto* Pack = World->Inventory.Find(5);
            TestTrue(TEXT("mace in hand"), Hand && Hand->Proto == 1 && Hand->Qty == 1 && Hand->Hits == 200
                && Hand->Slot == TEXT("hand") && Hand->Location == 0);
            TestTrue(TEXT("coins in pack"), Pack && Pack->Proto == 2 && Pack->Qty == 500
                && Pack->Slot == TEXT("pack") && Pack->Location == 0);
        }
        if (I >= 50)
        {
            const auto* Rows = World->Stats.Find(1);
            TestTrue(TEXT("mana update"), Rows && Rows->Find(2) && Rows->Find(2)->Value == (I >= 101 ? 19 : 18));
        }
        TestEqual(TEXT("Blink"), World->Spells.Contains(32), I >= 85);
        TestEqual(TEXT("Mace training"), World->Skills.Contains(452), I >= 85);
    }
    TestTrue(TEXT("complete"), Replay.Status() == EPlayback::Complete);
    TestEqual(TEXT("all frames applied"), Replay.Consumed(), 303);
    return true;
}

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FArrivalRecoveryTest, "Voxilian.Runtime.Arrival.Recovery",
    EAutomationTestFlags::EditorContext | EAutomationTestFlags::ProductFilter)

bool FArrivalRecoveryTest::RunTest(const FString& Parameters)
{
    FArrivalReplay Replay;
    for (int32 Cut = 0; Cut < 49; ++Cut)
    {
        if (!Replay.Start() || Replay.Consumed() != 55 || Replay.Tick() != 4200 || Replay.Session().Visible())
        {
            AddError(FString::Printf(TEXT("dirty start on attempt %d"), Cut));
            return false;
        }
        for (int32 Step = 0; Step < Cut; ++Step)
        {
            if (!Replay.Advance()) { return false; }
        }
        TestEqual(TEXT("staged before interruption"), Replay.Session().StagedChunks(), Cut * 4);
        Replay.Stop();
        if (Replay.Advance() || Replay.Status() != EPlayback::Stopped || Replay.Tick() || Replay.Consumed()
            || Replay.Session().Visible() || Replay.Session().Phase() != EPhase::Closed
            || Replay.Session().StagedCells() || Replay.Session().StagedChunks() || Replay.Session().ServerTick())
        {
            AddError(FString::Printf(TEXT("retained session after interruption at tick %d"), 4200 + Cut));
            return false;
        }
    }
    for (int32 Pass = 0; Pass < 2; ++Pass)
    {
        if (!Replay.Start()) { return false; }
        for (int32 Tick = 1; Tick <= 144; ++Tick)
        {
            if (!Replay.Advance()) { return false; }
        }
        const auto* World = Replay.Session().Visible();
        TestTrue(TEXT("fresh completed session"), Replay.Status() == EPlayback::Complete
            && Replay.Consumed() == 303 && World && World->Cells.Num() == 49 && World->Chunks.Num() == 196
            && World->Entities.Num() == 2 && !World->Entities.Contains(3) && World->Inventory.Num() == 2
            && World->Inventory.Contains(4) && World->Inventory.Contains(5) && World->Inventory[5].Qty == 500);
    }
    return true;
}
}
#endif
