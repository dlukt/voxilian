#include "ArrivalAudit.h"

#if WITH_DEV_AUTOMATION_TESTS
#include "Client/ArrivalReplay.h"
#include "Misc/SecureHash.h"

namespace Voxilian::Client
{
namespace
{
DEFINE_LOG_CATEGORY_STATIC(LogArrivalAudit, Log, All);

// Match the sorted grid addresses and the complete uncompressed bytes.
// Include each address in the checksum so even two exchanged chunks differ.
FString TerrainChecksum(const FWorldState& World)
{
    FSHA1 Checksum;
    auto Address = [&](TCHAR Type, FIntPoint Grid)
    {
        const FString Key = FString::Printf(TEXT("%c%d,%d|"), Type, Grid.X, Grid.Y);
        const FTCHARToUTF8 Bytes(*Key);
        Checksum.Update(reinterpret_cast<const uint8*>(Bytes.Get()), Bytes.Length());
    };
    auto ByGrid = [](FIntPoint A, FIntPoint B) { return A.X != B.X ? A.X < B.X : A.Y < B.Y; };
    TArray<FIntPoint> Keys = World.Cells;
    Keys.Sort(ByGrid);
    for (FIntPoint Cell : Keys) { Address('C', Cell); }
    World.Chunks.GenerateKeyArray(Keys);
    Keys.Sort(ByGrid);
    for (FIntPoint Key : Keys)
    {
        Address('T', Key);
        const auto& Data = World.Chunks[Key];
        Checksum.Update(Data.GetData(), Data.Num());
    }
    Checksum.Final();
    FSHAHash Digest;
    Checksum.GetHash(Digest.Hash);
    return Digest.ToString().ToLower();
}
}

bool FArrivalAudit::ReadPackets() const
{
    if (!bEnabled) { return true; }
    FClientSession Session;
    const auto Packets = ReadArrival();
    for (int32 I = 0; I < Packets.Num(); ++I)
    {
        const auto& Frame = Packets[I];
        const uint16 Op = Frame[0] | (Frame[1] << 8);
        const auto Direction = Op < 200 ? Wire::EDirection::ClientToServer : Wire::EDirection::ServerToClient;
        if (!Session.Accept(Frame, Direction)) { return false; }
        Observe(FString::Printf(TEXT("F%d"), I + 1), Session);
    }
    return Packets.Num() == 303;
}

void FArrivalAudit::Observe(const FString& Label, const FClientSession& Session) const
{
    if (!bEnabled) { return; }
    const auto* State = Session.Visible();
    if (!State)
    {
        UE_LOG(LogArrivalAudit, Display, TEXT("SALTWIND %s %u hidden %d %d"),
            *Label, Session.ServerTick(), Session.StagedCells(), Session.StagedChunks());
        return;
    }
    TArray<FString> Rows;
    for (const auto& Pair : State->Entities)
    {
        const auto& E = Pair.Value;
        Rows.Add(FString::Printf(TEXT("actor=%u,%d,%d,%d,%d,%d,%d,%d"),
            E.Entity, E.Kind, E.Proto, E.Pos.X, E.Pos.Y, E.Pos.Z, E.Angle, E.Speed));
    }
    for (const auto& Pair : State->Inventory)
    {
        const auto& Item = Pair.Value;
        Rows.Add(FString::Printf(TEXT("item=%u,%d,%d,%d,%d,%u,%s"),
            Item.Item, Item.Proto, Item.Qty, Item.Hits, Item.Location, Item.Container, *Item.Slot));
    }
    for (const auto& Shop : State->Shops)
    {
        for (const auto& Offer : Shop.Value)
        {
            Rows.Add(FString::Printf(TEXT("offer=%u,%d,%u,%d"), Shop.Key, Offer.Listing, Offer.Price, Offer.Qty));
        }
    }
    auto Stats = [&](const FString& Kind, const auto& Values)
    {
        for (const auto& Pair : Values)
        {
            const auto& S = Pair.Value;
            Rows.Add(FString::Printf(TEXT("%s=%d,%d,%d,%d,%d"), *Kind, Pair.Key, S.Value, S.Min, S.Max, S.CurMax));
        }
    };
    for (const auto& Pair : State->Stats) { Stats(FString::Printf(TEXT("stat%u"), Pair.Key), Pair.Value); }
    Stats(TEXT("spell"), State->Spells);
    Stats(TEXT("skill"), State->Skills);
    Rows.Sort();
    UE_LOG(LogArrivalAudit, Display, TEXT("SALTWIND %s %u visible %d %d %s %s"),
        *Label, Session.ServerTick(), State->Cells.Num(), State->Chunks.Num(),
        *TerrainChecksum(*State), *FString::Join(Rows, TEXT(" ")));
}
}
#endif
