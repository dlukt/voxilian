#include "VoxilianProtocol.h"

#include "Containers/StringConv.h"

namespace Voxilian::Wire
{
namespace
{
constexpr int32 MaxCount = 1024;
constexpr int32 TokenLimit = 8192;
constexpr int32 ChatLimit = 512;

// Match the Godot reader before converting to FString. String conversion
// can replace malformed sequences and embedded NUL can hide a suffix.
bool ValidText(TConstArrayView<uint8> Bytes)
{
    int32 I = 0;
    while (I < Bytes.Num())
    {
        const uint8 Lead = Bytes[I++];
        if (!Lead) { return false; }
        if (Lead < 0x80) { continue; }
        if (Lead < 0xc2 || Lead > 0xf4) { return false; }
        const int32 Count = Lead < 0xe0 ? 1 : Lead < 0xf0 ? 2 : 3;
        if (Bytes.Num() - I < Count) { return false; }

        // Exclude non-shortest forms, UTF-16 surrogates and values above U+10FFFF.
        const uint8 Next = Bytes[I];
        if ((Lead == 0xe0 && Next < 0xa0) || (Lead == 0xed && Next > 0x9f)
            || (Lead == 0xf0 && Next < 0x90) || (Lead == 0xf4 && Next > 0x8f)) { return false; }
        for (int32 J = 0; J < Count; ++J)
        {
            if ((Bytes[I++] & 0xc0) != 0x80) { return false; }
        }
    }
    return true;
}

struct FReader
{
    TConstArrayView<uint8> Rest;

    template <typename T>
    bool Read(T& Out)
    {
        static_assert(std::is_integral_v<T> && sizeof(T) <= sizeof(uint64));
        constexpr int32 Size = sizeof(T);
        if (Rest.Num() < Size) { return false; }
        uint64 Value = 0;
        for (int32 I = 0; I < Size; ++I) { Value |= uint64(Rest[I]) << (8 * I); }
        Rest = Rest.RightChop(Size);
        Out = static_cast<T>(Value);
        return true;
    }

    bool Read(FIntVector& Pos) { return Fields(Pos.X, Pos.Y, Pos.Z); }
    bool Read(FIntPoint& Cell) { return Fields(Cell.X, Cell.Y); }

    template <typename... T>
    bool Fields(T&... Values)
    {
        return (Read(Values) && ...);
    }

    bool Angle(uint16& Value) { return Read(Value) && Value <= 4095; }

    bool Blob(TConstArrayView<uint8>& Data, int32 Limit)
    {
        uint16 Length;
        if (!Read(Length) || Length > Limit || Length > Rest.Num()) { return false; }
        Data = Rest.Left(Length);
        Rest = Rest.RightChop(Length);
        return true;
    }

    bool Text(FString& Value, int32 Limit = 1024)
    {
        TConstArrayView<uint8> Bytes;
        if (!Blob(Bytes, Limit) || !ValidText(Bytes)) { return false; }
        if (Bytes.IsEmpty()) { Value.Reset(); return true; }
        const auto Chars = StringCast<TCHAR>(reinterpret_cast<const UTF8CHAR*>(Bytes.GetData()), Bytes.Num());
        Value = FString(Chars.Length(), Chars.Get());
        return true;
    }

    template <SIZE_T N>
    bool Fixed(uint8 (&Bytes)[N])
    {
        if (Rest.Num() < int32(N)) { return false; }
        FMemory::Memcpy(Bytes, Rest.GetData(), N);
        Rest = Rest.RightChop(N);
        return true;
    }

    template <typename CountType = uint16, typename T>
    bool Numbers(TArray<T>& Items)
    {
        CountType Count;
        if (!Read(Count) || int32(Count) > MaxCount || int32(Count) > Rest.Num() / int32(sizeof(T))) { return false; }
        Items.SetNum(Count);
        for (T& Value : Items)
        {
            if (!Read(Value)) { return false; }
        }
        return true;
    }

    // Only repeated records have entry lengths. Give each decoder a view
    // ending at its own boundary and leave any new suffix inside that view.
    template <typename T, typename Decoder>
    bool Entries(TArray<T>& Items, Decoder Decode, int32 Limit = MaxCount)
    {
        uint16 Count;
        if (!Read(Count) || Count > Limit || Count > Rest.Num() / 2) { return false; }
        Items.Reserve(Count);
        for (int32 I = 0; I < Count; ++I)
        {
            FReader Entry;
            if (!Blob(Entry.Rest, MAX_uint16) || !Decode(Entry, Items.AddDefaulted_GetRef())) { return false; }
        }
        return true;
    }
};

template <typename T>
T& Start(FMessage& Message)
{
    Message.Payload.Emplace<T>();
    return Message.Payload.Get<T>();
}

bool ReadEntity(FReader& In, FEntity& Data)
{
    return In.Fields(Data.Entity, Data.Kind, Data.Proto, Data.Pos) && In.Angle(Data.Angle) && In.Read(Data.Speed);
}

bool ReadStat(FReader& In, FStatEntry& Data)
{
    return In.Fields(Data.StatId, Data.Value, Data.Min, Data.Max, Data.CurMax);
}

bool ReadItem(FReader& In, FInventoryEntry& Data)
{
    return In.Fields(Data.Item, Data.Proto, Data.Qty, Data.Hits, Data.Location, Data.Container)
        && In.Text(Data.Slot);
}

bool ReadPayload(FReader& In, FMessage& Message)
{
    switch (Message.Op)
    {
    case EOp::Hello:
    {
        auto& V = Start<FHello>(Message);
        return In.Fields(V.ClientVersion, V.ProtoVersion) && In.Text(V.AccessToken, TokenLimit);
    }
    case EOp::Reauth: return In.Text(Start<FReauth>(Message).AccessToken, TokenLimit);
    case EOp::Move:
    {
        auto& V = Start<FMove>(Message);
        return In.Fields(V.InputSeq, V.HeldDirs, V.RunFlag) && In.Angle(V.Yaw);
    }
    case EOp::Attack: return In.Read(Start<FAttack>(Message).Target);
    case EOp::Cast:
    {
        auto& V = Start<FCast>(Message);
        return In.Fields(V.Spell, V.Target);
    }
    case EOp::Use:
    {
        auto& V = Start<FUse>(Message);
        return In.Fields(V.Kind, V.Id) && (V.Kind != 0 || V.Id <= MAX_uint16);
    }
    case EOp::Get:
    {
        auto& V = Start<FGet>(Message);
        return In.Fields(V.Entity, V.Item);
    }
    case EOp::Drop:
    case EOp::Eat: return In.Read(Start<FItemRef>(Message).Item);
    case EOp::Put:
    {
        auto& V = Start<FPut>(Message);
        return In.Fields(V.Item, V.Container);
    }
    case EOp::Give:
    {
        auto& V = Start<FGive>(Message);
        return In.Fields(V.Target, V.Item, V.Qty);
    }
    case EOp::Offer:
    {
        auto& V = Start<FOffer>(Message);
        return In.Read(V.Target) && In.Numbers(V.Items);
    }
    case EOp::Counter: return In.Numbers(Start<FCounter>(Message).Items);
    case EOp::Buy:
    {
        auto& V = Start<FBuy>(Message);
        return In.Fields(V.Vendor, V.Listing, V.Qty);
    }
    case EOp::Rest: return In.Read(Start<FRest>(Message).State);
    case EOp::Say:
    {
        auto& V = Start<FSay>(Message);
        return In.Read(V.Channel) && In.Text(V.Text, ChatLimit);
    }
    case EOp::SayGroup: return In.Text(Start<FSayGroup>(Message).Text, ChatLimit);
    case EOp::CharacterCreate:
    {
        auto& V = Start<FCharacterCreate>(Message);
        return In.Read(V.Slot) && In.Text(V.Name) && In.Fields(V.Gender, V.HairStyle, V.HairColor, V.SkinTone)
            && In.Fixed(V.Parts) && In.Fixed(V.Stats) && In.Numbers(V.Spells) && In.Numbers(V.Skills);
    }
    case EOp::CharacterDelete:
    case EOp::EnterWorld: return In.Read(Start<FSlot>(Message).Slot);
    case EOp::Ack: return In.Read(Start<FAck>(Message).AckSeq);
    case EOp::AdminCommand:
        return In.Entries(Start<FAdminCommand>(Message).Args,
            [](FReader& Entry, FString& Arg) { return Entry.Text(Arg, 256); }, 5);

    case EOp::Welcome:
    {
        auto& V = Start<FWelcome>(Message);
        return In.Fields(V.ServerTimeMs, V.Chunk, V.AoiRadius) && In.Numbers<uint8>(V.TickRates)
            && In.Fields(V.Mode, V.Seed, V.WorldVersion);
    }
    case EOp::Error:
    {
        auto& V = Start<FError>(Message);
        return In.Read(V.Code) && In.Text(V.Message);
    }
    case EOp::CellSnapshot:
    {
        auto& V = Start<FCellSnapshot>(Message);
        return In.Read(V.Cell) && In.Entries(V.Entities, ReadEntity);
    }
    case EOp::EntityCreate: return ReadEntity(In, Start<FEntity>(Message));
    case EOp::EntityMove:
    {
        auto& V = Start<FEntityMove>(Message);
        return In.Fields(V.Entity, V.Pos) && In.Angle(V.Angle) && In.Fields(V.Speed, V.LastInput);
    }
    case EOp::EntityRemove: return In.Read(Start<FEntityRemove>(Message).Entity);
    case EOp::Stat:
    {
        auto& V = Start<FStat>(Message);
        return In.Read(V.Entity) && ReadStat(In, V.Entry);
    }
    case EOp::StatGroup:
    {
        auto& V = Start<FStatGroup>(Message);
        return In.Read(V.Entity) && In.Entries(V.Stats, ReadStat);
    }
    case EOp::Said:
    {
        auto& V = Start<FSaid>(Message);
        return In.Fields(V.From, V.Channel) && In.Text(V.Text, ChatLimit);
    }
    case EOp::Effect:
    {
        auto& V = Start<FEffect>(Message);
        return In.Fields(V.Id, V.Target, V.Pos);
    }
    case EOp::InventoryDelta: return In.Entries(Start<FInventoryDelta>(Message).Items, ReadItem);
    case EOp::OfferUpdate:
    {
        auto& V = Start<FOfferUpdate>(Message);
        return In.Fields(V.With, V.State) && In.Entries(V.Items, [](FReader& Entry, FOfferItem& Item)
        {
            return Entry.Fields(Item.Item, Item.Qty);
        });
    }
    case EOp::TradeResult: return In.Read(Start<FTradeResult>(Message).Ok);
    case EOp::Death: return In.Read(Start<FDeath>(Message).Victim);
    case EOp::Respawn: return In.Read(Start<FRespawn>(Message).Pos);
    case EOp::CharacterListResult:
        return In.Entries(Start<FCharacterListResult>(Message).Characters, [](FReader& Entry, FCharacterSummary& V)
        {
            return Entry.Read(V.Slot) && Entry.Text(V.Name) && Entry.Read(V.Level);
        });
    case EOp::CharacterOp:
    {
        auto& V = Start<FCharacterOp>(Message);
        return In.Fields(V.Operation, V.Ok);
    }
    case EOp::ChunkFragment:
    {
        auto& V = Start<FChunkFragment>(Message);
        TConstArrayView<uint8> Data;
        if (!In.Fields(V.Cell, V.Chunk, V.Fragment, V.Count) || !In.Blob(Data, 61440)) { return false; }
        V.Bytes.Append(Data.GetData(), Data.Num());
        return true;
    }
    case EOp::ShopList:
    {
        auto& V = Start<FShopList>(Message);
        return In.Read(V.Vendor) && In.Entries(V.Listings, [](FReader& Entry, FShopListing& Item)
        {
            return Entry.Fields(Item.Listing, Item.Price, Item.Qty);
        });
    }
    case EOp::AdminResult:
    {
        auto& V = Start<FAdminResult>(Message);
        return In.Fields(V.RequestSeq, V.Status);
    }
    case EOp::Accept:
    case EOp::Cancel:
    case EOp::SafetyToggle:
    case EOp::RespawnAck:
    case EOp::CharacterList:
    case EOp::LeaveWorld:
    case EOp::ReauthOK:
    case EOp::WorldReady:
        return true;
    }
    return false;
}

TOptional<FMessage> Parse(TConstArrayView<uint8> Bytes)
{
    if (Bytes.Num() < 12 || Bytes.Num() > MaxFrameSize) { return {}; }
    FReader In{Bytes};
    FMessage Message;
    uint16 Op;
    if (!In.Fields(Op, Message.Version, Message.Seq, Message.Tick)) { return {}; }
    Message.Op = static_cast<EOp>(Op);
    if (!ReadPayload(In, Message)) { return {}; }
    return Message;
}

struct FWriter
{
    TArray<uint8> Data;

    template <typename T>
    void Number(T Value)
    {
        static_assert(std::is_unsigned_v<T>);
        for (SIZE_T I = 0; I < sizeof(T); ++I) { Data.Add(uint8(Value >> (8 * I))); }
    }

    bool Text(const FString& Value, int32 Limit)
    {
        if (Value.IsEmpty() || Value.Len() > Limit) { return false; }
        const FTCHARToUTF8 Utf8(*Value, Value.Len());
        const TConstArrayView<uint8> Bytes(reinterpret_cast<const uint8*>(Utf8.Get()), Utf8.Length());
        if (Bytes.Num() > Limit || !ValidText(Bytes)) { return false; }
        Number(uint16(Bytes.Num()));
        Data.Append(Bytes.GetData(), Bytes.Num());
        return true;
    }

    bool Numbers(TConstArrayView<uint16> Values)
    {
        if (Values.Num() > MaxCount) { return false; }
        Number(uint16(Values.Num()));
        for (uint16 Value : Values) { Number(Value); }
        return true;
    }

    bool WritePayload(const FMessage& M)
    {
        const auto& P = M.Payload;
        switch (M.Op)
        {
        case EOp::Hello:
        {
            const auto* V = P.TryGet<FHello>();
            if (!V || V->ProtoVersion != 1) { return false; }
            Number(V->ClientVersion);
            Number(V->ProtoVersion);
            return Text(V->AccessToken, TokenLimit);
        }
        case EOp::Reauth:
            return P.IsType<FReauth>() && Text(P.Get<FReauth>().AccessToken, TokenLimit);
        case EOp::Move:
        {
            const auto* V = P.TryGet<FMove>();
            if (!V || V->Yaw >= 4096) { return false; }
            Number(V->InputSeq);
            Number(V->HeldDirs);
            Number(V->RunFlag);
            Number(V->Yaw);
            return true;
        }
        case EOp::Buy:
        {
            const auto* V = P.TryGet<FBuy>();
            if (!V || !V->Vendor || !V->Listing || !V->Qty) { return false; }
            Number(V->Vendor);
            Number(V->Listing);
            Number(V->Qty);
            return true;
        }
        case EOp::Say:
        {
            const auto* V = P.TryGet<FSay>();
            if (!V) { return false; }
            Number(V->Channel);
            return Text(V->Text, ChatLimit);
        }
        case EOp::CharacterList:
        case EOp::LeaveWorld:
            return P.IsType<FEmpty>();
        case EOp::CharacterCreate:
        {
            const auto* V = P.TryGet<FCharacterCreate>();
            if (!V || V->Slot > 1) { return false; }
            Number(V->Slot);
            if (!Text(V->Name, 1024)) { return false; }
            Number(V->Gender);
            Number(V->HairStyle);
            Number(V->HairColor);
            Number(V->SkinTone);
            Data.Append(V->Parts, UE_ARRAY_COUNT(V->Parts));
            Data.Append(V->Stats, UE_ARRAY_COUNT(V->Stats));
            return Numbers(V->Spells) && Numbers(V->Skills);
        }
        case EOp::EnterWorld:
            if (!P.IsType<FSlot>() || P.Get<FSlot>().Slot > 1) { return false; }
            Number(P.Get<FSlot>().Slot);
            return true;
        case EOp::Ack:
            if (!P.IsType<FAck>()) { return false; }
            Number(P.Get<FAck>().AckSeq);
            return true;
        default: return false;
        }
    }
};

bool Supported(const FWelcome& World)
{
    return World.ServerTimeMs != 0 && World.Chunk == 16 && World.AoiRadius == 96
        && World.TickRates.Num() == 1 && World.TickRates[0] == 20
        && World.WorldVersion == 1 && (World.Mode == 1 || (World.Mode == 0 && World.Seed == 0));
}
}

TArray<uint8> EncodeRequest(const FMessage& Message)
{
    if (Message.Version != 1) { return {}; }
    FWriter Out;
    Out.Number(uint16(Message.Op));
    Out.Number(Message.Version);
    Out.Number(Message.Seq);
    Out.Number(Message.Tick);
    if (!Out.WritePayload(Message) || Out.Data.Num() > MaxFrameSize) { return {}; }
    return MoveTemp(Out.Data);
}

TOptional<FMessage> DecodeFrame(TConstArrayView<uint8> Bytes, EDirection Direction)
{
    auto Message = Parse(Bytes);
    if (!Message || !Message->Version) { return {}; }
    const bool bServer = uint16(Message->Op) >= 200;
    if (bServer != (Direction == EDirection::ServerToClient)) { return {}; }
    if (const auto* Hello = Message->Payload.TryGet<FHello>(); Hello && Hello->ProtoVersion != 1) { return {}; }
    if (const auto* World = Message->Payload.TryGet<FWelcome>(); World && !Supported(*World)) { return {}; }
    return Message;
}

#if WITH_DEV_AUTOMATION_TESTS && WITH_EDITOR
TOptional<FMessage> DecodeFixture(TConstArrayView<uint8> Bytes)
{
    auto Message = Parse(Bytes);
    if (!Message || Message->Version != 0 || Message->Seq != 0x01020304 || Message->Tick != 0x05060708)
    {
        return {};
    }
    return Message;
}
#endif
}
