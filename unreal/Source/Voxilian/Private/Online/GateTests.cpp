#include "OnlineTestChannel.h"

#if WITH_DEV_AUTOMATION_TESTS && WITH_EDITOR
#include "Client/ArrivalReplay.h"
#include "Misc/AutomationTest.h"
#include "World/WorldV1.h"

namespace Voxilian::Client
{
namespace
{
void AppendSigned(TArray<uint8>& Row, int32 Value)
{
    const uint32 V = uint32(Value);
    Row.Append({uint8(V), uint8(V >> 8), uint8(V >> 16), uint8(V >> 24)});
}

TArray<uint8> OnRoad(int32 X)
{
    TArray<uint8> Bytes;
    AppendSigned(Bytes, X);
    Bytes.AddZeroed(8);
    Bytes.Append({0, 0, 35});
    return Bytes;
}

bool EnterForCrossing(FClientSession& Session, bool bProcedural)
{
    // Use the recorded market and its private inventory as the starting
    // point. Procedural v1 announces seed 125 and omits all 196 chunks.
    auto Frames = ReadArrival();
    if (Frames.Num() < 255 || Frames[0].Num() != 39) { return false; }
    if (bProcedural)
    {
        Frames[0][26] = 1;
        Frames[0][27] = 125;
    }
    for (int32 I = 0; I <= 254; ++I)
    {
        auto& Frame = Frames[I];
        if (bProcedural && Frame[0] == 218) { continue; }
        if (bProcedural && I >= 251) { Frame[4] -= 196; }
        const auto Direction = Frame[0] < 200 ? Wire::EDirection::ClientToServer : Wire::EDirection::ServerToClient;
        if (!Session.Accept(Frame, Direction)) { return false; }
    }
    return Session.Visible() != nullptr;
}
}

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FGateJourneyTest, "Voxilian.Runtime.Online.Gate.Journey",
    EAutomationTestFlags::EditorContext | EAutomationTestFlags::ProductFilter)

bool FGateJourneyTest::RunTest(const FString& Parameters)
{
    for (const bool bProcedural : {false, true})
    {
        FClientSession Session;
        if (!TestTrue(TEXT("enter once"), EnterForCrossing(Session, bProcedural))) { return false; }
        auto Push = [&](uint8 Op, const TArray<uint8>& Bytes)
        {
            return Session.Accept(OnlineTest::ServerEvent(Op, Session.LastServerSeq() + 1, Bytes),
                Wire::EDirection::ServerToClient);
        };
        auto Move = [&](int32 X, int32 Acknowledged = 0)
        {
            TArray<uint8> Bytes{1,0,0,0};
            Bytes.Append(OnRoad(X));
            AppendSigned(Bytes, Acknowledged);
            return Push(205, Bytes);
        };
        const auto* World = Session.Visible();
        if (!bProcedural)
        {
            for (FIntPoint Cell : World->Cells)
            {
                for (uint32 Index = 0; Index < 4; ++Index)
                {
                    if (!TestTrue(TEXT("classic layout matches the recorded server chunk"),
                        World->Chunks.FindChecked(ChunkKey(Cell, Index)) == WorldV1::AuthoredChunk(Cell, Index)))
                    {
                        return false;
                    }
                }
            }
        }
        if (!TestTrue(TEXT("reach the gate"), Move(-84800))) { return false; }
        FLiveWalk Walk;
        Walk.Start(*World, 0.);
        TestTrue(TEXT("no early transfer"), World->MaterialAt({-224, 0, 0}) == -1 && World->Travelers.Num() == 1);
        // Six steps in flight while running west. Only the first two
        // were acknowledged at the portal.
        const FWalkInput Run{FWalkInput::Forward, 3072, true};
        for (int32 I = 1; I <= 6; ++I) { Walk.Advance(*World, Run, .05 * I); }
        // As in the Go journey, a 203 containing self precedes the
        // coalescible 205. Its classic floor arrives several ticks later.
        TArray<uint8> Vault;
        AppendSigned(Vault, -7);
        AppendSigned(Vault, 0);
        auto Row = Vault;
        Row.Append({1,0,22,0,1,0,0,0,1,0,0});
        Row.Append(OnRoad(-224000));
        if (!TestTrue(TEXT("change district"), Push(203, Row)))
        {
            return false;
        }
        Walk.Snapshot(*World);
        TestTrue(TEXT("old vendor out of view before 206"), !World->Fletcher().Vendor && World->Shops.Contains(2)
            && World->Travelers.Contains(3) && !World->InView(3) && World->InView(1));
        if (!Push(206, {2,0,0,0}) || !Push(206, {3,0,0,0})) { return false; }
        TestTrue(TEXT("only the vault and owner remain"), World->Cells == WorldV1::Coverage({-7, 0})
            && World->MaterialAt({-80, 0, 0}) == -1 && World->Travelers.IsEmpty() && World->Shops.IsEmpty()
            && World->Entities.Num() == 1 && World->Entities.Contains(1));
        TestTrue(TEXT("landing has a floor before the first fragment"),
            World->MaterialAt({-224, -1, 0}) > 0 && World->MaterialAt({-224, 0, 0}) == 0);
        TestEqual(TEXT("a landing preview is never a received chunk"),
            World->Chunks.Num(), bProcedural ? World->Cells.Num() * 4 : 0);
        if (!Move(-224000, 1)) { return false; }
        Walk.Reconcile(*World, 26);
        TestTrue(TEXT("replay exactly four steps beyond the landing"), Walk.Portals() == 1 && !Walk.Corrections()
            && Walk.Current().Feet.Equals(FVector(-225.4, 0, 0), 1.e-6));
        Walk.Advance(*World, {}, .35);
        if (!Move(-224700, 2)) { return false; }
        Walk.Reconcile(*World, 28);
        if (!Move(-225400, 3)) { return false; }
        Walk.Reconcile(*World, 30);
        if (!Move(-225400, 4)) { return false; }
        Walk.Reconcile(*World, 31);
        TestTrue(TEXT("release settles without an extra correction"), !Walk.Moving() && !Walk.Corrections()
            && Walk.Current().Feet.Equals(FVector(-225.4, 0, 0), 1.e-6));
        auto Floor = Vault;
        Floor.Append({0,0,0,0, 0,0, 1,0, 4,0, 1,0,16,2});
        if (!bProcedural)
        {
            TestEqual(TEXT("preview stays near the landing"), World->MaterialAt({-300, 0, 0}), -1);
            if (!TestTrue(TEXT("server replaces preview"), Push(218, Floor))) { return false; }
            TestTrue(TEXT("real bytes win immediately"), World->Chunks.Num() == 1 && World->ChangedLandings.Num() == 1
                && World->MaterialAt({-224, 0, 0}) == 2);
        }
        // A 205 can also be the first report of the new owner position.
        if (!Move(-216125, 4)) { return false; }
        Walk.Reconcile(*World, 71);
        if (!Move(-80000, 4)) { return false; }
        Walk.Reconcile(*World, 72);
        if (!bProcedural && !Push(218, Floor)) { return false; }
        // A traveler in town can be announced before the distant floor.
        TArray<uint8> Visitor{7,0,0,0,1,0,0};
        Visitor.Append(OnRoad(0));
        if (!TestTrue(TEXT("receive town traveler"), Push(204, Visitor))) { return false; }
        TestTrue(TEXT("wait for a surface before showing the traveler"),
            World->Travelers.Contains(7) && World->InView(7) == bProcedural);
        if (!bProcedural)
        {
            // Position (0,0) can be on the upper edge of chunk (-1,-1)
            // after rounding to wire millimetres.
            TArray<uint8> Town;
            AppendSigned(Town, -1);
            AppendSigned(Town, -1);
            Town.Append({3,0,0,0, 0,0, 1,0, 7,0, 1,0,1,7,0,15,0});
            if (!TestTrue(TEXT("receive town floor"), Push(218, Town))) { return false; }
            TestTrue(TEXT("town traveler visible on arrival of the floor"), World->InView(7));
        }
        TestTrue(TEXT("return on one session"), Session.Visible() == World && Walk.Portals() == 2
            && World->Cells == WorldV1::Coverage({-3, 0}) && World->MaterialAt({-80, 0, 0}) == 0
            && World->MaterialAt({-224, 0, 0}) == -1 && World->MaterialAt({-225, 0, 0}) == -1
            && World->ChangedLandings.IsEmpty() && World->Pack().Coins == 500 && World->Pack().bMace);
    }
    return true;
}
}
#endif
