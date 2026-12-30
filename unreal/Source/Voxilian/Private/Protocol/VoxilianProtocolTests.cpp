#include "VoxilianProtocol.h"

#if WITH_DEV_AUTOMATION_TESTS && WITH_EDITOR
#include "FixtureBytes.h"
#include "Misc/AutomationTest.h"
#include "Misc/FileHelper.h"
#include "Misc/Paths.h"
#include "HAL/FileManager.h"

namespace Voxilian::Wire
{
namespace
{
FString Fixtures()
{
    return FPaths::ProjectDir() / TEXT("../testdata/protocol");
}

TArray<uint8> Fixture(const FString& Name)
{
    TArray<uint8> Hex;
    if (!FFileHelper::LoadFileToArray(Hex, *(Fixtures() / Name))) { return {}; }
    return DecodeFixtureHex(Hex);
}

// Match the independently specified examples in internal/proto/golden_test.go.
// Welcome and Hello have dedicated tests for their unusual version fields.
bool MatchesExample(const FMessage& Message)
{
    const auto& P = Message.Payload;
    const auto Op = Message.Op;
    if (P.IsType<FEmpty>())
    {
        return Op == EOp::Accept || Op == EOp::Cancel || Op == EOp::SafetyToggle
            || Op == EOp::RespawnAck || Op == EOp::CharacterList || Op == EOp::LeaveWorld
            || Op == EOp::ReauthOK || Op == EOp::WorldReady;
    }
    if (P.IsType<FHello>()) { return Op == EOp::Hello; }
    if (P.IsType<FWelcome>()) { return Op == EOp::Welcome; }
    if (const auto* V = P.TryGet<FReauth>()) { return Op == EOp::Reauth && V->AccessToken == TEXT("reauth-token"); }
    if (const auto* V = P.TryGet<FMove>())
    {
        return Op == EOp::Move && V->InputSeq == 0xa1b2c3d4 && V->HeldDirs == 5 && V->RunFlag == 1 && V->Yaw == 0x123;
    }
    if (const auto* V = P.TryGet<FAttack>()) { return Op == EOp::Attack && V->Target == 0x01020304; }
    if (const auto* V = P.TryGet<FCast>()) { return Op == EOp::Cast && V->Spell == 0x0506 && V->Target == 0x0708090a; }
    if (const auto* V = P.TryGet<FUse>()) { return Op == EOp::Use && V->Kind == 0 && V->Id == 0x1234; }
    if (const auto* V = P.TryGet<FGet>()) { return Op == EOp::Get && V->Entity == 0x01020304 && V->Item == 0x05060708; }
    if (const auto* V = P.TryGet<FItemRef>())
    {
        return (Op == EOp::Drop && V->Item == 0x11223344) || (Op == EOp::Eat && V->Item == 0x01020304);
    }
    if (const auto* V = P.TryGet<FPut>()) { return Op == EOp::Put && V->Item == 0x01020304 && V->Container == 0xa1b2c3d4; }
    if (const auto* V = P.TryGet<FGive>())
    {
        return Op == EOp::Give && V->Target == 0x01020304 && V->Item == 0x05060708 && V->Qty == 0x090a;
    }
    if (const auto* V = P.TryGet<FOffer>())
    {
        return Op == EOp::Offer && V->Target == 0x01020304 && V->Items == TArray<uint32>{0x05060708, 0xa1b2c3d4};
    }
    if (const auto* V = P.TryGet<FCounter>()) { return Op == EOp::Counter && V->Items == TArray<uint32>{0x01020304, 0x05060708}; }
    if (const auto* V = P.TryGet<FBuy>())
    {
        return Op == EOp::Buy && V->Vendor == 0x01020304 && V->Listing == 0x0506 && V->Qty == 0x0708;
    }
    if (const auto* V = P.TryGet<FRest>()) { return Op == EOp::Rest && V->State == 0xff; }
    if (const auto* V = P.TryGet<FSay>()) { return Op == EOp::Say && V->Channel == 3 && V->Text == TEXT("hé"); }
    if (const auto* V = P.TryGet<FSayGroup>()) { return Op == EOp::SayGroup && V->Text == TEXT("grüp"); }
    if (const auto* V = P.TryGet<FCharacterCreate>())
    {
        const uint8 Parts[] = {6, 7, 8, 9, 10}, Stats[] = {11, 12, 13, 14, 15, 16};
        return Op == EOp::CharacterCreate && V->Slot == 1 && V->Name == TEXT("Zoë") && V->Gender == 2
            && V->HairStyle == 3 && V->HairColor == 4 && V->SkinTone == 5
            && !FMemory::Memcmp(V->Parts, Parts, sizeof(Parts)) && !FMemory::Memcmp(V->Stats, Stats, sizeof(Stats))
            && V->Spells == TArray<uint16>{0x1111, 0x2222} && V->Skills == TArray<uint16>{0x3333};
    }
    if (const auto* V = P.TryGet<FSlot>())
    {
        return (Op == EOp::EnterWorld && V->Slot == 0) || (Op == EOp::CharacterDelete && V->Slot == 1);
    }
    if (const auto* V = P.TryGet<FAck>()) { return Op == EOp::Ack && V->AckSeq == 0xa1b2c3d4; }
    if (const auto* V = P.TryGet<FAdminCommand>())
    {
        return Op == EOp::AdminCommand && V->Args == TArray<FString>{TEXT("kick"), TEXT("demo-1")};
    }

    if (const auto* V = P.TryGet<FError>()) { return Op == EOp::Error && V->Code == 0x1234 && V->Message == TEXT("oops-é"); }
    if (const auto* V = P.TryGet<FCellSnapshot>())
    {
        if (Op != EOp::CellSnapshot || V->Cell != FIntPoint(-2, 3) || V->Entities.Num() != 1) { return false; }
        const auto& E = V->Entities[0];
        return E.Entity == 0x01020304 && E.Kind == 2 && E.Proto == 0x0506
            && E.Pos == FIntVector(-1000, 2000, -3000) && E.Angle == 0x123 && E.Speed == 7;
    }
    if (const auto* V = P.TryGet<FEntity>())
    {
        return Op == EOp::EntityCreate && V->Entity == 0x01020304 && V->Kind == 3 && V->Proto == 0x0506
            && V->Pos == FIntVector(-1, 2, -3) && V->Angle == 0x123 && V->Speed == 4;
    }
    if (const auto* V = P.TryGet<FEntityMove>())
    {
        return Op == EOp::EntityMove && V->Entity == 0x01020304 && V->Pos == FIntVector(1234, -5678, 9012)
            && V->Angle == 0x123 && V->Speed == 7 && V->LastInput == 0xa1b2c3d4;
    }
    if (const auto* V = P.TryGet<FEntityRemove>()) { return Op == EOp::EntityRemove && V->Entity == 0xa1b2c3d4; }
    if (const auto* V = P.TryGet<FStat>())
    {
        const auto& S = V->Entry;
        return Op == EOp::Stat && V->Entity == 0x01020304 && S.StatId == 3 && S.Value == -123
            && S.Min == -200 && S.Max == 1000 && S.CurMax == 999;
    }
    if (const auto* V = P.TryGet<FStatGroup>())
    {
        if (Op != EOp::StatGroup || V->Entity != 0x01020304 || V->Stats.Num() != 2) { return false; }
        const auto& A = V->Stats[0];
        const auto& B = V->Stats[1];
        return A.StatId == 1 && A.Value == 10 && A.Min == 0 && A.Max == 20 && A.CurMax == 15
            && B.StatId == 2 && B.Value == -5 && B.Min == -10 && B.Max == 30 && B.CurMax == 25;
    }
    if (const auto* V = P.TryGet<FSaid>())
    {
        return Op == EOp::Said && V->From == 0x01020304 && V->Channel == 3 && V->Text == TEXT("hé");
    }
    if (const auto* V = P.TryGet<FEffect>())
    {
        return Op == EOp::Effect && V->Id == 0x0506 && V->Target == 0x01020304 && V->Pos == FIntVector(-1, 2, -3);
    }
    if (const auto* V = P.TryGet<FInventoryDelta>())
    {
        if (Op != EOp::InventoryDelta || V->Items.Num() != 2) { return false; }
        const auto& A = V->Items[0];
        const auto& B = V->Items[1];
        return A.Item == 0x01020304 && A.Proto == 0x0506 && A.Qty == 7 && A.Hits == -1
            && A.Location == 0 && A.Container == 0 && A.Slot == TEXT("main")
            && B.Item == 0x11121314 && B.Proto == 0x1516 && B.Qty == 0x17 && B.Hits == 1234
            && B.Location == 1 && B.Container == 0x01020304 && B.Slot == TEXT("bag");
    }
    if (const auto* V = P.TryGet<FOfferUpdate>())
    {
        return Op == EOp::OfferUpdate && V->With == 0x01020304 && V->State == 0xff && V->Items.Num() == 2
            && V->Items[0].Item == 0x05060708 && V->Items[0].Qty == 9
            && V->Items[1].Item == 0x0a0b0c0d && V->Items[1].Qty == 0x0e0f;
    }
    if (const auto* V = P.TryGet<FTradeResult>()) { return Op == EOp::TradeResult && V->Ok == 0xff; }
    if (const auto* V = P.TryGet<FDeath>()) { return Op == EOp::Death && V->Victim == 0xa1b2c3d4; }
    if (const auto* V = P.TryGet<FRespawn>()) { return Op == EOp::Respawn && V->Pos == FIntVector(-1, 2, -3); }
    if (const auto* V = P.TryGet<FCharacterListResult>())
    {
        if (Op != EOp::CharacterListResult || V->Characters.Num() != 2) { return false; }
        const auto& A = V->Characters[0];
        const auto& B = V->Characters[1];
        return A.Slot == 0 && A.Name == TEXT("Ada") && A.Level == 20
            && B.Slot == 1 && B.Name == TEXT("Zoë") && B.Level == 42;
    }
    if (const auto* V = P.TryGet<FCharacterOp>()) { return Op == EOp::CharacterOp && V->Operation == 0xa5 && V->Ok == 0xff; }
    if (const auto* V = P.TryGet<FChunkFragment>())
    {
        return Op == EOp::ChunkFragment && V->Cell == FIntPoint(-2, 3) && V->Chunk == 0x01020304
            && V->Fragment == 0x0506 && V->Count == 0x0708 && V->Bytes == TArray<uint8>{0xaa, 0xbb, 0xcc};
    }
    if (const auto* V = P.TryGet<FShopList>())
    {
        if (Op != EOp::ShopList || V->Vendor != 0x01020304 || V->Listings.Num() != 2) { return false; }
        const auto& A = V->Listings[0];
        const auto& B = V->Listings[1];
        return A.Listing == 0x0506 && A.Price == 0x0708090a && A.Qty == 0x0b0c
            && B.Listing == 0x0d0e && B.Price == 0x0f101112 && B.Qty == 0x1314;
    }
    if (const auto* V = P.TryGet<FAdminResult>()) { return Op == EOp::AdminResult && V->RequestSeq == 0x01020304 && V->Status == 1; }
    return false;
}
}

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FProtocolWelcomeTest, "Voxilian.Runtime.Protocol.Welcome",
    EAutomationTestFlags::EditorContext | EAutomationTestFlags::ProductFilter)

bool FProtocolWelcomeTest::RunTest(const FString& Parameters)
{
    const TArray<uint8> Bytes = Fixture(TEXT("200_welcome.hex"));
    if (!TestEqual(TEXT("fixture size"), Bytes.Num(), 41)) { return false; }
    const auto Message = DecodeFixture(Bytes);
    if (!TestTrue(TEXT("decode the example welcome"), Message.IsSet())) { return false; }
    TestTrue(TEXT("opcode"), Message->Op == EOp::Welcome);
    TestEqual(TEXT("fixture version"), Message->Version, uint16(0));
    TestEqual(TEXT("sequence"), Message->Seq, 0x01020304u);
    TestEqual(TEXT("tick"), Message->Tick, 0x05060708u);
    const auto* Welcome = Message->Payload.TryGet<FWelcome>();
    if (!TestNotNull(TEXT("welcome payload"), Welcome)) { return false; }
    TestEqual(TEXT("server time"), Welcome->ServerTimeMs, uint64(0x0102030405060708));
    TestEqual(TEXT("chunk edge"), Welcome->Chunk, uint8(16));
    TestEqual(TEXT("area of interest"), Welcome->AoiRadius, uint16(96));
    TestTrue(TEXT("example tick rates"), Welcome->TickRates == TArray<uint16>{20, 10});
    TestEqual(TEXT("generator"), Welcome->Mode, uint8(1));
    TestEqual(TEXT("seed"), Welcome->Seed, uint64(0x1112131415161718));
    TestEqual(TEXT("example world"), Welcome->WorldVersion, 0x21222324u);
    return true;
}

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FProtocolVersionTest, "Voxilian.Runtime.Protocol.RuntimeWelcome",
    EAutomationTestFlags::EditorContext | EAutomationTestFlags::ProductFilter)

bool FProtocolVersionTest::RunTest(const FString& Parameters)
{
    constexpr auto Inbound = EDirection::ServerToClient;
    TArray<uint8> Bytes = Fixture(TEXT("200_welcome.hex"));
    if (Bytes.Num() != 41) { return false; }
    TestFalse(TEXT("fixture never enters play"), DecodeFrame(Bytes, Inbound).IsSet());
    Bytes[2] = 1;
    TestFalse(TEXT("unsupported descriptor"), DecodeFrame(Bytes, Inbound).IsSet());
    // Switch to the classic v1 descriptor with a single 20 Hz rate.
    Bytes[23] = 1;
    Bytes.RemoveAt(26, 2);
    FMemory::Memzero(Bytes.GetData() + 26, 13);
    Bytes[35] = 1;
    TestTrue(TEXT("classic world"), DecodeFrame(Bytes, Inbound).IsSet());
    TestFalse(TEXT("fixture rejects live traffic"), DecodeFixture(Bytes).IsSet());
    TestFalse(TEXT("wrong direction"), DecodeFrame(Bytes, EDirection::ClientToServer).IsSet());
    for (int32 Index : {20, 21, 23, 24, 26, 27, 35})
    {
        auto Invalid = Bytes;
        Invalid[Index] = 2;
        TestFalse(FString::Printf(TEXT("unsupported field at %d"), Index), DecodeFrame(Invalid, Inbound).IsSet());
    }
    auto NoTime = Bytes;
    FMemory::Memzero(NoTime.GetData() + 12, 8);
    TestFalse(TEXT("zero timestamp"), DecodeFrame(NoTime, Inbound).IsSet());

    Bytes[2] = 4;
    Bytes[26] = 1;
    FMemory::Memset(Bytes.GetData() + 27, 0xff, 8);
    Bytes.Add(0xab);
    const auto Future = DecodeFrame(Bytes, Inbound);
    if (!TestTrue(TEXT("additive runtime version"), Future.IsSet())) { return false; }
    const auto* World = Future->Payload.TryGet<FWelcome>();
    if (!TestNotNull(TEXT("procedural world"), World)) { return false; }
    TestEqual(TEXT("full unsigned seed"), World->Seed, MAX_uint64);
    return true;
}

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FProtocolFixtureTest, "Voxilian.Runtime.Protocol.Fixtures",
    EAutomationTestFlags::EditorContext | EAutomationTestFlags::ProductFilter)

bool FProtocolFixtureTest::RunTest(const FString& Parameters)
{
    TArray<FString> Names;
    IFileManager::Get().FindFiles(Names, *(Fixtures() / TEXT("*.hex")), true, false);
    Names.Sort();
    TSet<int32> Remaining;
    for (int32 Op = 100; Op <= 127; ++Op) { Remaining.Add(Op); }
    for (int32 Op = 200; Op <= 221; ++Op) { Remaining.Add(Op); }
    for (const FString& Name : Names)
    {
        if (Name.StartsWith(TEXT("_"))) { continue; }
        const int32 Op = FCString::Atoi(*Name);
        if (!TestTrue(*Name, Name.StartsWith(FString::FromInt(Op) + TEXT("_")) && Remaining.Remove(Op) == 1))
        {
            return false;
        }
        const auto Bytes = Fixture(Name);
        const auto Message = DecodeFixture(Bytes);
        if (!TestTrue(*Name, Message.IsSet())) { return false; }
        TestEqual(*Name, int32(Message->Op), Op);
        TestTrue(*Name, MatchesExample(*Message));
        TestEqual(*Name, Message->Version, uint16(0));
        TestEqual(*Name, Message->Seq, 0x01020304u);
        TestEqual(*Name, Message->Tick, 0x05060708u);
        const EDirection Direction = Op < 200 ? EDirection::ClientToServer : EDirection::ServerToClient;
        TestFalse(*Name, DecodeFrame(Bytes, Direction).IsSet());
        for (int32 End = 0; End < Bytes.Num(); ++End)
        {
            if (DecodeFixture(MakeConstArrayView(Bytes).Left(End)))
            {
                AddError(FString::Printf(TEXT("Accepted %s truncated to %d bytes"), *Name, End));
                return false;
            }
        }
    }
    return TestTrue(TEXT("one fixture per v1 opcode"), Remaining.IsEmpty());
}

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FOnlineRequestsTest, "Voxilian.Runtime.Online.Requests",
    EAutomationTestFlags::EditorContext | EAutomationTestFlags::ProductFilter)

bool FOnlineRequestsTest::RunTest(const FString& Parameters)
{
    TArray<FString> Names;
    IFileManager::Get().FindFiles(Names, *(Fixtures() / TEXT("1*.hex")), true, false);
    int32 Count = 0;
    for (const auto& Name : Names)
    {
        auto Bytes = Fixture(Name);
        auto M = DecodeFixture(Bytes);
        if (!TestTrue(*Name, M.IsSet())) { return false; }
        switch (M->Op)
        {
        case EOp::Hello:
            M->Payload.Get<FHello>().ProtoVersion = 1;
            Bytes[16] = 1;
            Bytes[17] = 0;
            break;
        case EOp::Reauth:
        case EOp::Move:
        case EOp::Buy:
        case EOp::Say:
        case EOp::CharacterList:
        case EOp::CharacterCreate:
        case EOp::EnterWorld:
        case EOp::Ack:
        case EOp::LeaveWorld:
            break;
        default: continue;
        }
        ++Count;
        M->Version = 1;
        Bytes[2] = 1;
        TestTrue(*Name, EncodeRequest(*M) == Bytes);
    }
    TestEqual(TEXT("outgoing requests"), Count, 10);
    FMessage Buy{EOp::Buy, 1, 21, 503, {}};
    Buy.Payload.Emplace<FBuy>(FBuy{42, 2201, 0});
    TestTrue(TEXT("empty order"), EncodeRequest(Buy).IsEmpty());
    Buy.Payload.Get<FBuy>().Qty = 1;
    TestEqual(TEXT("vendor, listing, lots and header only"), EncodeRequest(Buy).Num(), 20);
    FMessage Say{EOp::Say, 1, 22, 504, {}};
    Say.Payload.Emplace<FSay>(FSay{1, FString::ChrN(256, TCHAR(0xe9))});
    TestEqual(TEXT("512 bytes of speech"), EncodeRequest(Say).Num(), 527);
    Say.Payload.Get<FSay>().Text += TEXT("!");
    TestTrue(TEXT("limit applies to encoded bytes"), EncodeRequest(Say).IsEmpty());
    FMessage Movement{EOp::Move, 1, 21, 503, {}};
    Movement.Payload.Emplace<FMove>(FMove{9, 1, 0, 4096});
    TestTrue(TEXT("yaw must fit 12 bits"), EncodeRequest(Movement).IsEmpty());
    Movement.Payload.Get<FMove>().Yaw = 4095;
    TestEqual(TEXT("four intent fields and header only"), EncodeRequest(Movement).Num(), 20);
    FMessage Invalid{EOp::Hello, 1, 1, 0, {}};
    TestTrue(TEXT("wrong payload"), EncodeRequest(Invalid).IsEmpty());
    Invalid.Payload.Emplace<FHello>(FHello{1, 1, FString::ChrN(8193, 'a')});
    TestTrue(TEXT("oversized access"), EncodeRequest(Invalid).IsEmpty());
    Invalid.Payload.Get<FHello>().AccessToken = FString::ChrN(8192, 'a');
    TestEqual(TEXT("access limit"), EncodeRequest(Invalid).Num(), 8212);
    return true;
}

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FProtocolTextTest, "Voxilian.Runtime.Protocol.Utf8",
    EAutomationTestFlags::EditorContext | EAutomationTestFlags::ProductFilter)

bool FProtocolTextTest::RunTest(const FString& Parameters)
{
    const auto Source = Fixture(TEXT("118_say_group.hex"));
    if (Source.Num() < 14) { return false; }
    auto Text = [&](const TArray<uint8>& Data)
    {
        TArray<uint8> Bytes(Source.GetData(), 12);
        Bytes.Add(uint8(Data.Num()));
        Bytes.Add(uint8(Data.Num() >> 8));
        Bytes.Append(Data);
        return DecodeFixture(Bytes);
    };
    const auto Message = Text({0xef, 0xbb, 0xbf, 0xc3, 0xa9, 0xf0, 0x9f, 0x8c, 0xb2});
    if (!TestTrue(TEXT("length is in bytes"), Message.IsSet())) { return false; }
    const auto* Chat = Message->Payload.TryGet<FSayGroup>();
    if (!TestNotNull(TEXT("group chat payload"), Chat)) { return false; }
    TestEqual(TEXT("preserve BOM and non-BMP text"), Chat->Text, FString(TEXT("\uFEFF\u00E9\U0001F332")));
    TestTrue(TEXT("empty text"), Text({}).IsSet());
    TestFalse(TEXT("embedded NUL"), Text({'a', 0, 'b'}).IsSet());
    TestFalse(TEXT("continuation without lead"), Text({0x80}).IsSet());
    TestFalse(TEXT("missing continuation"), Text({0xc3, 'a'}).IsSet());
    TestFalse(TEXT("overlong encoding"), Text({0xe0, 0x80, 0xbf}).IsSet());
    TestFalse(TEXT("surrogate"), Text({0xed, 0xa0, 0x80}).IsSet());
    TestFalse(TEXT("truncated character"), Text({0xe2, 0x82}).IsSet());
    TestFalse(TEXT("above U+10FFFF"), Text({0xf4, 0x90, 0x80, 0x80}).IsSet());
    return true;
}

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FProtocolHelloTest, "Voxilian.Runtime.Protocol.ClientHello",
    EAutomationTestFlags::EditorContext | EAutomationTestFlags::ProductFilter)

bool FProtocolHelloTest::RunTest(const FString& Parameters)
{
    auto Bytes = Fixture(TEXT("100_hello.hex"));
    const auto Sample = DecodeFixture(Bytes);
    if (!TestTrue(TEXT("example hello"), Sample.IsSet() && Bytes.Num() == 26)) { return false; }
    const auto* Data = Sample->Payload.TryGet<FHello>();
    if (!TestNotNull(TEXT("hello fields"), Data)) { return false; }
    TestEqual(TEXT("client version"), Data->ClientVersion, 0x11223344u);
    TestEqual(TEXT("sample protocol version"), Data->ProtoVersion, uint16(0x5566));
    TestTrue(TEXT("sample token includes multibyte text"), Data->AccessToken == TEXT("tok-\u00e9"));

    constexpr auto Outbound = EDirection::ClientToServer;
    Bytes[2] = 1;
    TestFalse(TEXT("fixture protocol cannot open a live session"), DecodeFrame(Bytes, Outbound).IsSet());
    Bytes[16] = 1;
    Bytes[17] = 0;
    TestTrue(TEXT("current protocol"), DecodeFrame(Bytes, Outbound).IsSet());
    Bytes[2] = 2;
    Bytes.Add(0xab);
    TestTrue(TEXT("new message version with same protocol"), DecodeFrame(Bytes, Outbound).IsSet());
    TestFalse(TEXT("unexpected hello direction"), DecodeFrame(Bytes, EDirection::ServerToClient).IsSet());
    Bytes[2] = 0;
    TestFalse(TEXT("version zero even with current protocol"), DecodeFrame(Bytes, Outbound).IsSet());
    Bytes[4] = 0;
    TestFalse(TEXT("not a canonical test header"), DecodeFixture(Bytes).IsSet());
    return true;
}

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FProtocolBoundsTest, "Voxilian.Runtime.Protocol.Bounds",
    EAutomationTestFlags::EditorContext | EAutomationTestFlags::ProductFilter)

bool FProtocolBoundsTest::RunTest(const FString& Parameters)
{
    constexpr auto Client = EDirection::ClientToServer;
    constexpr auto Server = EDirection::ServerToClient;
    auto Sized = [](uint8 Op, int32 Offset, int32 Count, int32 Stride, EDirection Direction)
    {
        TArray<uint8> Bytes;
        Bytes.SetNumZeroed(Offset + 2 + Count * Stride);
        Bytes[0] = Op;
        Bytes[2] = 1;
        Bytes[Offset] = uint8(Count);
        Bytes[Offset + 1] = uint8(Count >> 8);
        FMemory::Memset(Bytes.GetData() + Offset + 2, 'x', Count * Stride);
        return DecodeFrame(Bytes, Direction).IsSet();
    };
    TestTrue(TEXT("8 KiB token"), Sized(101, 12, 8192, 1, Client));
    TestFalse(TEXT("token exceeds cap"), Sized(101, 12, 8193, 1, Client));
    TestTrue(TEXT("512 chat bytes"), Sized(209, 17, 512, 1, Server));
    TestFalse(TEXT("chat exceeds cap"), Sized(209, 17, 513, 1, Server));
    TestTrue(TEXT("1024 string bytes"), Sized(202, 14, 1024, 1, Server));
    TestFalse(TEXT("string exceeds cap"), Sized(202, 14, 1025, 1, Server));
    TestTrue(TEXT("1024 handles"), Sized(111, 12, 1024, 4, Client));
    TestFalse(TEXT("too many handles"), Sized(111, 12, 1025, 4, Client));
    TestTrue(TEXT("60 KiB fragment"), Sized(218, 28, 61440, 1, Server));
    TestFalse(TEXT("fragment exceeds cap"), Sized(218, 28, 61441, 1, Server));

    TArray<uint8> Frame;
    Frame.SetNumZeroed(65536);
    Frame[0] = 219;
    Frame[2] = 2;
    TestTrue(TEXT("64 KiB including header"), DecodeFrame(Frame, Server).IsSet());
    Frame.Add(0);
    TestFalse(TEXT("one extra byte"), DecodeFrame(Frame, Server).IsSet());
    Frame.SetNum(12);
    Frame[0] = 222;
    TestFalse(TEXT("unknown opcode"), DecodeFrame(Frame, Server).IsSet());

    Frame = Fixture(TEXT("102_move.hex"));
    if (Frame.Num() != 20) { return false; }
    Frame[18] = 0xff;
    Frame[19] = 0x0f;
    TestTrue(TEXT("last angle"), DecodeFixture(Frame).IsSet());
    Frame[18] = 0;
    Frame[19] = 0x10;
    TestFalse(TEXT("angle overflow"), DecodeFixture(Frame).IsSet());

    Frame = Fixture(TEXT("105_use.hex"));
    if (Frame.Num() != 17) { return false; }
    Frame[15] = 1;
    TestFalse(TEXT("skill must fit uint16"), DecodeFixture(Frame).IsSet());
    Frame[12] = 1;
    TestTrue(TEXT("item handles use all 32 bits"), DecodeFixture(Frame).IsSet());

    auto Args = [&](int32 Count, int32 Length)
    {
        TArray<uint8> Bytes = {127,0, 1,0, 0,0,0,0, 0,0,0,0, uint8(Count),0};
        for (int32 I = 0; I < Count; ++I)
        {
            Bytes.Append({uint8(Length+2),uint8((Length+2)>>8),uint8(Length),uint8(Length>>8)});
            for (int32 J = 0; J < Length; ++J) { Bytes.Add('a'); }
        }
        return DecodeFrame(Bytes, Client).IsSet();
    };
    TestTrue(TEXT("five 256-byte arguments"), Args(5, 256));
    TestFalse(TEXT("argument exceeds cap"), Args(1, 257));
    TestFalse(TEXT("too many arguments"), Args(6, 1));
    return true;
}

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FProtocolEntryTest, "Voxilian.Runtime.Protocol.Entries",
    EAutomationTestFlags::EditorContext | EAutomationTestFlags::ProductFilter)

bool FProtocolEntryTest::RunTest(const FString& Parameters)
{
    constexpr auto Server = EDirection::ServerToClient;
    auto List = Fixture(TEXT("216_character_list_result.hex"));
    if (List.Num() != 35) { return false; }
    List[2] = 4;
    List[14] = 10;
    List.Insert(0x11, 24);
    List.Insert(0x22, 25);
    List.Add(0x33);
    const auto Future = DecodeFrame(List, Server);
    TestTrue(TEXT("skip entry suffix before next character and frame suffix after list"),
        Future.IsSet() && Future->Version == 4 && MatchesExample(*Future));
    List[14] = 7;
    TestFalse(TEXT("level cannot borrow a byte from the next record"), DecodeFrame(List, Server).IsSet());
    List[14] = List[15] = 0xff;
    TestFalse(TEXT("entry cannot overrun frame"), DecodeFrame(List, Server).IsSet());

    auto Chunk = Fixture(TEXT("218_chunk_fragment.hex"));
    if (Chunk.Num() != 33) { return false; }
    Chunk[2] = 2;
    Chunk.Add(0xdd);
    const auto Fragment = DecodeFrame(Chunk, Server);
    TestTrue(TEXT("suffix stays out of chunk data"), Fragment.IsSet() && MatchesExample(*Fragment));
    Chunk[28] = 5;
    TestFalse(TEXT("short blob"), DecodeFrame(Chunk, Server).IsSet());
    return true;
}

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FProtocolTraceTest, "Voxilian.Runtime.Protocol.ArrivalFrames",
    EAutomationTestFlags::EditorContext | EAutomationTestFlags::ProductFilter)

bool FProtocolTraceTest::RunTest(const FString& Parameters)
{
    const FString Path = FPaths::ProjectDir() / TEXT("../testdata/replay/saltwind.hex");
    TArray<uint8> File;
    if (!TestTrue(TEXT("read Saltwind arrival"), FFileHelper::LoadFileToArray(File, *Path))) { return false; }
    int32 Start = 0, Frames = 0, Cells = 0, Fragments = 0, Requests = 0;
    for (int32 I = 0; I <= File.Num(); ++I)
    {
        if (I != File.Num() && File[I] != '\n') { continue; }
        if (I == Start && I == File.Num()) { break; }
        const auto Bytes = DecodeFixtureHex(MakeConstArrayView(File).Slice(Start, I - Start));
        Start = I + 1;
        if (Bytes.Num() < 12) { AddError(TEXT("short arrival frame")); return false; }
        const bool bRequest = Bytes[0] == 121 || Bytes[0] == 124;
        const auto Message = DecodeFrame(Bytes, bRequest ? EDirection::ClientToServer : EDirection::ServerToClient);
        if (!Message || Message->Version != 1 || DecodeFixture(Bytes))
        {
            AddError(FString::Printf(TEXT("invalid runtime frame at line %d"), Frames + 1));
            return false;
        }
        ++Frames;
        Requests += bRequest;
        Cells += Message->Op == EOp::CellSnapshot;
        Fragments += Message->Op == EOp::ChunkFragment;
    }
    TestEqual(TEXT("frames"), Frames, 303);
    TestEqual(TEXT("requests"), Requests, 2);
    TestEqual(TEXT("snapshots"), Cells, 49);
    TestEqual(TEXT("fragments"), Fragments, 196);
    return true;
}
}
#endif
