#include "OnlineClient.h"

#if WITH_DEV_AUTOMATION_TESTS && WITH_EDITOR
#include "Client/ArrivalReplay.h"
#include "DesktopChannel.h"
#include "HAL/PlatformProcess.h"
#include "Misc/AutomationTest.h"

namespace Voxilian::Client
{
namespace
{
const FEndpoints Loopback{TEXT("http://127.0.0.1:8180/realms/voxilian"), TEXT("ws://127.0.0.1:8080/ws")};

struct FTestChannel final : IChannel
{
    bool Open = false;
    bool Closed = false;
    TArray<TArray<uint8>> Inbox, Sent;
    bool Start(const FString&) override { Open = true; Closed = false; return true; }
    bool Write(TConstArrayView<uint8> Bytes) override
    {
        if (!Open) { return false; }
        Sent.Emplace(Bytes);
        return true;
    }
    ERead Read(TArray<uint8>& Bytes) override
    {
        if (Inbox.IsEmpty()) { return Closed ? ERead::Closed : ERead::Idle; }
        Bytes = MoveTemp(Inbox[0]);
        Inbox.RemoveAt(0);
        return ERead::Message;
    }
    void Stop() override { Open = false; Inbox.Reset(); }
    void Event(const ANSICHAR* Json)
    {
        Inbox.Emplace(reinterpret_cast<const uint8*>(Json), FCStringAnsi::Strlen(Json));
    }
    bool Verb(const ANSICHAR* Text) const
    {
        return !Sent.IsEmpty() && Sent.Last().Num() == FCStringAnsi::Strlen(Text) &&
            FMemory::Memcmp(Sent.Last().GetData(), Text, Sent.Last().Num()) == 0;
    }
    bool Packet(Wire::EOp Expected, uint32 Sequence) const
    {
        if (Sent.IsEmpty()) { return false; }
        const auto M = Wire::DecodeFrame(Sent.Last(), Wire::EDirection::ClientToServer);
        return M && M->Op == Expected && M->Seq == Sequence;
    }
};

TArray<uint8> ServerEvent(uint8 Op, uint32 Sequence, const TArray<uint8>& Payload = {})
{
    TArray<uint8> Packet{Op, 0, 1, 0, uint8(Sequence), uint8(Sequence >> 8), 0, 0, 33, 0, 0, 0};
    Packet.Append(Payload);
    return Packet;
}

const char* ShortLogin = R"({"kind":"token","access":"example","seconds":30})";
}

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FCompanionTest, "Voxilian.Runtime.Online.Companion",
    EAutomationTestFlags::EditorContext | EAutomationTestFlags::ProductFilter)

bool FCompanionTest::RunTest(const FString& Parameters)
{
    // Use the real helper without a browser, a keyring or a network.
    FDesktopChannel Broker(FDesktopChannel::EKind::Browser);
    for (int32 I = 0; I < 3; ++I)
    {
        if (!TestTrue(TEXT("helper present"), Broker.Start(Loopback.Issuer))) { return false; }
        if (!TestTrue(TEXT("no saved login"), Broker.Write({'r','e','f','r','e','s','h'}))) { return false; }
        if (!TestTrue(TEXT("sign out"), Broker.Write({'l','o','g','o','u','t'}))) { return false; }
        TArray<FString> Replies;
        TArray<uint8> Bytes;
        const double Limit = FPlatformTime::Seconds() + 4.;
        while (FPlatformTime::Seconds() < Limit)
        {
            const auto Result = Broker.Read(Bytes);
            if (Result == ERead::Closed) { break; }
            if (Result == ERead::Idle) { FPlatformProcess::Sleep(.001); continue; }
            Bytes.Add(0);
            Replies.Add(UTF8_TO_TCHAR(reinterpret_cast<ANSICHAR*>(Bytes.GetData())));
        }
        Broker.Stop();
        TestTrue(TEXT("both events before EOF"), Replies == TArray<FString>{
            TEXT("{\"kind\":\"no_session\"}"), TEXT("{\"kind\":\"signed_out\"}")});
    }
    return true;
}

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FAccountTest, "Voxilian.Runtime.Online.Account",
    EAutomationTestFlags::EditorContext | EAutomationTestFlags::ProductFilter)

bool FAccountTest::RunTest(const FString& Parameters)
{
    using Wire::EOp;
    FTestChannel Broker, Socket;
    FOnlineClient Game(Broker, Socket);
    auto Frames = ReadArrival();
    if (!TestEqual(TEXT("public recording"), Frames.Num(), 303)) { return false; }
    Game.SignIn(Loopback, 3.);
    TestTrue(TEXT("explicit login, no saved session"), Broker.Verb("login") && !Socket.Open);
    Broker.Event(R"({"kind":"browser"})");
    Game.Tick(4.);
    Game.SignOut();
    TestTrue(TEXT("cancel closes callback"), !Broker.Open && Game.Screen() == EScreen::Home);
    Game.SignIn(Loopback, 5.);
    Broker.Event(ShortLogin);
    Game.Tick(6.);
    TestTrue(TEXT("authenticated transport"), Socket.Packet(EOp::Hello, 1));
    Socket.Inbox.Add(Frames[0]);
    Socket.Inbox.Add(Frames[2]);
    Game.Tick(7.);
    TestTrue(TEXT("first list"), Socket.Packet(EOp::CharacterList, 2) && Game.Screen() == EScreen::Roster && Game.RosterVersion() == 1);
    Game.Enter(1);
    TestTrue(TEXT("empty slot"), Socket.Sent.Num() == 2);
    Wire::FCharacterCreate New{};
    New.Slot = 1;
    New.Name = TEXT("Zoë");
    Game.Create(New);
    Game.Enter(0);
    TestTrue(TEXT("one pending operation"), Socket.Packet(EOp::CharacterCreate, 3));
    Socket.Inbox.Add(ServerEvent(202, 3, {7, 0, 4, 0, 'o','o','p','s'}));
    Game.Tick(8.);
    TestTrue(TEXT("safe name conflict"), Game.Screen() == EScreen::Roster && Game.Notice().Contains(TEXT("name"))
        && !Game.Notice().Contains(TEXT("oops")));
    Game.EditName();
    TestTrue(TEXT("editing clears only the stale rejection"), Game.Notice().IsEmpty() && Game.Session().Roster().Num() == 1
        && Socket.Sent.Num() == 3);
    Game.Create(New);
    Socket.Inbox.Add(ServerEvent(217, 4, {1, 1}));
    Game.Tick(9.);
    TestTrue(TEXT("reload after successful create"), Socket.Packet(EOp::CharacterList, 5));
    Socket.Inbox.Add(ServerEvent(216, 5, {1,0,9,0,1,4,0,'Z','o',0xc3,0xab,20,0}));
    Game.Tick(10.);
    Game.Enter(1);
    TestTrue(TEXT("second character"), Socket.Packet(EOp::EnterWorld, 6) && Game.RosterVersion() == 2);
    Socket.Inbox.Add(ServerEvent(217, 6, {3, 1}));
    Game.Tick(18.);
    Game.Tick(26.);
    TestTrue(TEXT("refresh within staged entry"), Broker.Verb("refresh") && !Game.Session().Visible());
    Broker.Event(ShortLogin);
    Game.Tick(27.);
    TestTrue(TEXT("renewal does not restart entry"), Socket.Packet(EOp::Reauth, 7));
    Socket.Inbox.Add(ServerEvent(201, 7));
    for (int32 I = 5; I < 251; ++I)
    {
        auto Row = Frames[I];
        Row[4] = uint8(I + 3);
        Row[5] = uint8((I + 3) >> 8);
        Socket.Inbox.Add(Row);
    }
    Game.Tick(28.);
    TestTrue(TEXT("no early world"), Game.Renewals() == 1 && Game.Session().StagedChunks() == 196 &&
        !Game.Session().Visible());
    Socket.Inbox.Add(ServerEvent(219, 254));
    Game.Tick(29.);
    TestTrue(TEXT("ready"), Socket.Packet(EOp::Ack, 8) && Game.Screen() == EScreen::Playing &&
        Game.Session().Visible() && Game.Session().Visible()->Name == TEXT("Zoë"));
    Game.Leave();
    TestTrue(TEXT("leave requests list"), Socket.Packet(EOp::CharacterList, 10));
    auto Late = Frames[252];
    Late[4] = 255;
    Late[5] = 0;
    Socket.Inbox.Add(Late);
    Socket.Inbox.Add(ServerEvent(216, 256, {0, 0}));
    Game.Tick(30.);
    TestTrue(TEXT("release only on list"), Game.Screen() == EScreen::Roster && !Game.Session().Visible()
        && Game.Session().Roster().IsEmpty());
    Game.Tick(48.);
    Game.SignOut();
    TestTrue(TEXT("logout while refreshing"), Broker.Verb("logout") && !Socket.Open);
    Broker.Event(ShortLogin);
    Broker.Event(R"({"kind":"signed_out"})");
    Game.Tick(49.);
    TestTrue(TEXT("no re-open"), Game.Screen() == EScreen::Home && !Broker.Open && !Socket.Open);
    return true;
}

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FOnlineMovementTest, "Voxilian.Runtime.Online.Movement.Connection",
    EAutomationTestFlags::EditorContext | EAutomationTestFlags::ProductFilter)

bool FOnlineMovementTest::RunTest(const FString& Parameters)
{
    using Wire::EOp;
    const auto Frames = ReadArrival();
    if (Frames.Num() < 252) { return false; }
    FTestChannel Broker, Socket;
    FOnlineClient Game(Broker, Socket);
    const FWalkInput Run{FWalkInput::Forward, 1024, true};
    auto Join = [&](double At)
    {
        Game.SignIn(Loopback, At - 3.);
        Broker.Event(R"({"kind":"token","access":"example","seconds":300})");
        Socket.Inbox.Add(Frames[0]);
        Socket.Inbox.Add(Frames[2]);
        Game.Tick(At - 2., Run);
        Game.Enter(0);
        for (int32 I = 4; I <= 250; ++I) { Socket.Inbox.Add(Frames[I]); }
        Game.Tick(At - 1., Run);
        TestTrue(TEXT("no intent during staging"), Socket.Packet(EOp::EnterWorld, 3));
        Socket.Inbox.Add(Frames[251]);
        Game.Tick(At, Run);
        return Socket.Packet(EOp::Ack, 4) && Game.Walk().InputSeq() == 0;
    };
    if (!TestTrue(TEXT("first arrival"), Join(5.))) { return false; }
    Game.Tick(5.05, Run);
    const auto First = Wire::DecodeFrame(Socket.Sent.Last(), Wire::EDirection::ClientToServer);
    TestTrue(TEXT("independent sequence and sample tick"), First && First->Op == EOp::Move && First->Seq == 5
        && First->Tick == 4250 && First->Payload.Get<Wire::FMove>().InputSeq == 1);
    Game.Tick(5.1, Run);
    const auto At = Game.Walk().Current().Feet;
    TestTrue(TEXT("predict ahead of unchanged owner"), At.Equals(FVector(.7, 0, 0), 1.e-6)
        && Game.Session().Visible() && Game.Session().Visible()->Entities[1].Pos == FIntVector::ZeroValue);

    Socket.Inbox.Add(ServerEvent(205, 251, {2,0,0,0, 4,0,0,0, 0,0,0,0, 0,0,0,0, 0,0, 0, 0,0,0,0}));
    Game.Tick(5.11, Run);
    TestTrue(TEXT("bystander never moves the camera"), Game.Walk().Current().Feet == At && !Game.Walk().Corrections());
    Socket.Inbox.Add(ServerEvent(205, 252, {1,0,0,0, 0xe8,3,0,0, 0,0,0,0, 0,0,0,0, 0,4, 0, 1,0,0,0}));
    Game.Tick(5.12, Run);
    TestTrue(TEXT("owner reconciles on receipt"), Game.Walk().Corrections() == 1
        && Game.Walk().Current().Feet == FVector(1, 0, 0));
    Socket.Closed = true;
    Game.Tick(5.13, Run);
    TestTrue(TEXT("loss drops prediction and world"), !Game.Session().Visible() && Game.Screen() == EScreen::Home
        && Game.Walk().InputSeq() == 0 && !Game.Walk().Moving() && Game.Walk().Current().Feet.IsZero());
    if (!TestTrue(TEXT("full baseline on reconnect"), Join(9.))) { return false; }
    Game.Tick(9.1);
    TestTrue(TEXT("no stale input after reconnect"), Game.Walk().Current().Feet.IsZero()
        && !Game.Walk().Corrections() && Socket.Packet(EOp::Ack, 4));
    Game.Tick(9.15, Run);
    Game.Leave();
    TestTrue(TEXT("allow time to release before leave"), Socket.Packet(EOp::Move, 5));
    Game.Tick(9.26, Run);
    if (!TestTrue(TEXT("release, leave, list"), Socket.Packet(EOp::CharacterList, 8))) { return false; }
    const auto Stop = Wire::DecodeFrame(Socket.Sent.Last(2), Wire::EDirection::ClientToServer);
    TestTrue(TEXT("leave sent a real zero control"), Stop && Stop->Op == EOp::Move
        && !Stop->Payload.Get<Wire::FMove>().HeldDirs && !Stop->Payload.Get<Wire::FMove>().RunFlag);
    return true;
}

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FMarketBoundaryTest, "Voxilian.Runtime.Online.Movement.Crossing",
    EAutomationTestFlags::EditorContext | EAutomationTestFlags::ProductFilter)

bool FMarketBoundaryTest::RunTest(const FString& Parameters)
{
    const auto Frames = ReadArrival();
    if (Frames.Num() < 252) { return false; }
    FClientSession Session;
    for (int32 I = 0; I <= 251; ++I)
    {
        if (!Session.Accept(Frames[I], Frames[I][0] < 200 ? Wire::EDirection::ClientToServer
                                                          : Wire::EDirection::ServerToClient)) { return false; }
    }
    uint32 Seq = Session.LastServerSeq();
    auto Push = [&](uint8 Op, const TArray<uint8>& Bytes)
    {
        return Session.Accept(ServerEvent(Op, ++Seq, Bytes), Wire::EDirection::ServerToClient);
    };
    // First step north from (0,0). A snapshot of the outer row and an
    // entire chunk can both beat the coalescible owner movement.
    const TArray<uint8> Cell{0,0,0,0, 252,255,255,255};
    auto Row = Cell;
    Row.Append({0,0});
    auto Chunk = Cell;
    Chunk.Append({0,0,0,0, 0,0, 1,0, 4,0, 1,0,16,2});
    const FVector North(0, 0, -128);
    if (!TestTrue(TEXT("hold incoming chunk"), Push(203, Row) && Push(218, Chunk))) { return false; }
    TestTrue(TEXT("wait for owner"), Session.Visible()->Chunks.Num() == 196
        && Session.Visible()->MaterialAt(North) == -1);
    // Zero after millimetre rounding is ambiguous. The new row identifies the side.
    TArray<uint8> Owner{1,0,0,0, 0,0,0,0, 0,0,0,0, 0,0,0,0, 0,0, 35, 1,0,0,0};
    if (!TestTrue(TEXT("enter north cell"), Push(205, Owner))) { return false; }
    TestTrue(TEXT("publish entered row and retire southern edge"), Session.Visible()->MaterialAt(North) == 2
        && Session.Visible()->Chunks.Num() == 169 && Session.Visible()->MaterialAt({0, 0, 97}) == -1);
    Chunk[8] = 1;
    if (!TestTrue(TEXT("late second chunk"), Push(218, Chunk) && Push(218, Chunk))) { return false; }
    TestTrue(TEXT("duplicates idempotent"), Session.Visible()->Chunks.Num() == 170
        && Session.Visible()->MaterialAt({16, 0, -128}) == 2);
    Row[4] = 3;
    Row[5] = Row[6] = Row[7] = 0;
    if (!TestTrue(TEXT("step back south"), Push(203, Row) && Push(205, Owner) && Push(218, Chunk))) { return false; }
    TestTrue(TEXT("delayed data cannot resurrect terrain"), Session.Visible()->Chunks.Num() == 168
        && Session.Visible()->MaterialAt(North) == -1 && Session.Visible()->Entities.Num() == 2);
    TestFalse(TEXT("invalid chunk index"), Push(218, {0,0,0,0, 0,0,0,0, 4,0,0,0, 0,0, 1,0, 4,0, 1,0,16,2}));
    return true;
}

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FOnlineBroadcastTest, "Voxilian.Runtime.Online.Broadcasts",
    EAutomationTestFlags::EditorContext | EAutomationTestFlags::ProductFilter)

bool FOnlineBroadcastTest::RunTest(const FString& Parameters)
{
    const auto Frames = ReadArrival();
    if (Frames.Num() < 252) { return false; }
    FTestChannel Broker, Socket;
    FOnlineClient Game(Broker, Socket);
    Game.SignIn(Loopback, 2.);
    Broker.Event(ShortLogin);
    Socket.Inbox.Add(Frames[0]);
    Socket.Inbox.Add(Frames[2]);
    Game.Tick(3.);
    Game.Enter(0);
    for (int32 I = 4; I <= 251; ++I) { Socket.Inbox.Add(Frames[I]); }
    Game.Tick(5.);
    if (!TestTrue(TEXT("market ready"), Socket.Packet(Wire::EOp::Ack, 4))) { return false; }
    Socket.Inbox.Add(ServerEvent(209, 251, {2,0,0,0,0,3,0,'h',0xc3,0xa9}));
    Socket.Inbox.Add(ServerEvent(210, 252, {6,0,2,0,0,0, 0,0,0,0, 0,0,0,0, 0,0,0,0}));
    Socket.Inbox.Add(ServerEvent(214, 253, {2,0,0,0}));
    Game.Tick(6.);
    TestTrue(TEXT("nearby speech, effect and death preserve the world"), Game.Screen() == EScreen::Playing &&
        Game.Session().Visible() && Game.Session().Visible()->Name == TEXT("Mira"));
    const auto Ack = Wire::DecodeFrame(Socket.Sent.Last(), Wire::EDirection::ClientToServer);
    TestTrue(TEXT("acknowledge through the broadcasts"), Socket.Packet(Wire::EOp::Ack, 5) && Ack &&
        Ack->Payload.Get<Wire::FAck>().AckSeq == 253);
    Socket.Inbox.Add(ServerEvent(209, 254, {2,0,0,0,0,5,0,'x'}));
    Game.Tick(7.);
    TestFalse(TEXT("truncated broadcast still fails closed"), Socket.Open);
    return true;
}

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FRenewalRetryTest, "Voxilian.Runtime.Online.RenewalRetry",
    EAutomationTestFlags::EditorContext | EAutomationTestFlags::ProductFilter)

bool FRenewalRetryTest::RunTest(const FString& Parameters)
{
    const auto Frames = ReadArrival();
    if (Frames.Num() < 3) { return false; }
    // A replacement token with a much longer lifetime is unusable until
    // the gateway confirms it, including after a long machine suspend.
    {
        FTestChannel Broker, Socket;
        FOnlineClient Game(Broker, Socket);
        Game.SignIn(Loopback, 2.);
        Broker.Event(ShortLogin);
        Socket.Inbox.Add(Frames[0]);
        Socket.Inbox.Add(Frames[2]);
        Game.Tick(3.);
        Game.Tick(23.);
        Broker.Event(R"({"kind":"token","access":"unconfirmed","seconds":300})");
        Socket.Inbox.Add(ServerEvent(202, 3, {6,0,0,0}));
        Game.Tick(24.);
        TestTrue(TEXT("old session still valid"), Socket.Open && Game.Screen() == EScreen::Roster);
        Game.Tick(123.);
        TestTrue(TEXT("unconfirmed token cannot extend grace"), !Socket.Open && Game.Notice().Contains(TEXT("expired")));
    }
    for (const uint8 Code : {6, 11})
    {
        FTestChannel Broker, Socket;
        FOnlineClient Game(Broker, Socket);
        Game.SignIn(Loopback, 2.);
        Broker.Event(ShortLogin);
        Socket.Inbox.Add(Frames[0]);
        Socket.Inbox.Add(Frames[2]);
        Game.Tick(3.);
        Game.Tick(23.);
        Broker.Event(R"({"kind":"token","access":"unconfirmed","seconds":300})");
        Game.Tick(24.);
        TestTrue(TEXT("first renewal"), Socket.Packet(Wire::EOp::Reauth, 3));
        Game.RefreshRoster();
        Socket.Inbox.Add(ServerEvent(202, 3, {Code,0,0,0}));
        Socket.Inbox.Add(ServerEvent(216, 4, {0,0}));
        Game.Tick(25.);
        TestTrue(TEXT("retry preserves later list request"), Game.Screen() == EScreen::Roster &&
            Game.RosterVersion() == 2 && Game.Renewals() == 0);
        Game.Tick(35.);
        TestTrue(TEXT("try another token before old grace ends"), Broker.Sent.Num() == 3 && Broker.Verb("refresh"));
        Broker.Event(ShortLogin);
        Game.Tick(36.);
        TestTrue(TEXT("second renewal"), Socket.Packet(Wire::EOp::Reauth, 5));
        Socket.Inbox.Add(ServerEvent(201, 5));
        Game.Tick(37.);
        Game.Tick(42.);
        TestTrue(TEXT("accepted renewal outlives first timeout"), Socket.Open && Game.Renewals() == 1);

        // A retry for an earlier character request must not consume
        // the response to a subsequent refresh.
        Game.Tick(56.);
        Game.RefreshRoster();
        Broker.Event(ShortLogin);
        Game.Tick(57.);
        Socket.Inbox.Add(ServerEvent(202, 6, {6,0,0,0}));
        Socket.Inbox.Add(ServerEvent(201, 7));
        Game.Tick(58.);
        TestTrue(TEXT("ordered error routing"), Game.Screen() == EScreen::Roster && Game.Renewals() == 2);
    }
    return true;
}

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FAccountFailureTest, "Voxilian.Runtime.Online.Failures",
    EAutomationTestFlags::EditorContext | EAutomationTestFlags::ProductFilter)

bool FAccountFailureTest::RunTest(const FString& Parameters)
{
    const FEndpoints Remote{TEXT("https://id.example.org/realms/voxilian"), TEXT("wss://game.example.org/ws")};
    TestTrue(TEXT("accepted endpoint pairs"), Loopback.Valid() && Remote.Valid());
    FTestChannel Broker, Socket;
    FOnlineClient Game(Broker, Socket);
    for (const auto& Host : {Loopback.Server, FString(TEXT("wss://user@a/ws")), FString(TEXT("wss://foo:65536/ws")),
        FString(TEXT("wss://foo:0/ws")), FString(TEXT("wss://a/ws?q")), FString(TEXT("wss://a-/ws"))})
    {
        Game.SignIn({Remote.Issuer, Host}, 1.);
        TestFalse(TEXT("invalid destination before browser"), Broker.Open);
    }
    Game.SignIn(Loopback, 2.);
    Game.Tick(184.);
    TestTrue(TEXT("callback timeout"), !Broker.Open && !Socket.Open && Game.Screen() == EScreen::Home);
    Game.SignIn(Loopback, 185.);
    Broker.Event(R"({"kind":"token","access":"dont-display","seconds":0})");
    Game.Tick(186.);
    TestTrue(TEXT("reject expired login"), !Socket.Open && !Game.Notice().Contains(TEXT("dont-display")));
    Game.SignIn(Loopback, 190.);
    Broker.Event(ShortLogin);
    Socket.Inbox.Add(ServerEvent(202, 1, {3,0,4,0,'o','o','p','s'}));
    Game.Tick(191.);
    TestTrue(TEXT("server expiry"), !Socket.Open && Game.Screen() == EScreen::Home
        && Game.Notice().Contains(TEXT("expired")) && !Game.Notice().Contains(TEXT("oops")));
    Game.SignIn(Loopback, 192.);
    Broker.Event(ShortLogin);
    Socket.Inbox.Add(ServerEvent(202, 2, {3,0,0,0}));
    Game.Tick(193.);
    TestTrue(TEXT("first sequence must be one"), !Socket.Open && !Game.Notice().Contains(TEXT("expired")));
    const auto Frames = ReadArrival();
    if (Frames.Num() < 3) { return false; }
    Game.SignIn(Loopback, 200.);
    Broker.Event(ShortLogin);
    Socket.Inbox.Add(Frames[0]);
    Socket.Inbox.Add(Frames[2]);
    Game.Tick(201.);
    Game.Tick(222.);
    Broker.Event(R"({"kind":"unavailable","error":"private"})");
    Game.Tick(223.);
    TestTrue(TEXT("transient outage preserves roster"), Socket.Open && !Game.Notice().Contains(TEXT("private")));
    Game.Tick(234.);
    Broker.Event(R"({"kind":"rejected"})");
    Game.Tick(235.);
    TestTrue(TEXT("invalid refresh clears roster"), !Socket.Open && !Broker.Open && Game.Session().Roster().IsEmpty());
    Game.SignIn(Loopback, 240.);
    Broker.Event(ShortLogin);
    Socket.Inbox.Add(Frames[0]);
    Socket.Inbox.Add(Frames[2]);
    Game.Tick(241.);
    Game.Tick(362.);
    TestTrue(TEXT("long suspension"), !Socket.Open && !Broker.Open && Game.Notice().Contains(TEXT("expired")));
    return true;
}
}
#endif

#if WITH_DEV_AUTOMATION_TESTS
#include "OnlineGame.h"
#include "Materials/Material.h"
#include "ProceduralMeshComponent.h"
#include "Saltwind/MarketTerrain.h"
#include "World/WorldV1.h"
#include "Engine/Engine.h"
#include "Engine/World.h"
#include "Misc/AutomationTest.h"

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FOnlineStartTest, "Voxilian.Online.Start",
    EAutomationTestFlags::ClientContext | EAutomationTestFlags::ProductFilter)

bool FOnlineStartTest::RunTest(const FString& Parameters)
{
    for (const auto& Context : GEngine->GetWorldContexts())
    {
        if (Context.WorldType != EWorldType::Game || !Context.World()) { continue; }
        auto* Mode = Context.World()->GetAuthGameMode<AOnlineGameMode>();
        if (!TestNotNull(TEXT("online mode"), Mode)) { return false; }
        const auto& Game = Mode->Account();
        TestTrue(TEXT("explicit sign-in only"), Game.Screen() == Voxilian::Client::EScreen::Home &&
            Game.Notice().IsEmpty() && Mode->HasLoginPanel());
        TestTrue(TEXT("no world behind the menu"), !Mode->Terrain() && !Game.Session().Visible() &&
            Game.Session().Roster().IsEmpty() && Game.Session().StagedCells() == 0);
        return true;
    }
    return false;
}
IMPLEMENT_SIMPLE_AUTOMATION_TEST(FMarketTerrainTest, "Voxilian.Online.Terrain",
    EAutomationTestFlags::ClientContext | EAutomationTestFlags::ProductFilter)

bool FMarketTerrainTest::RunTest(const FString& Parameters)
{
    using namespace Voxilian::Client;
    UWorld* World = nullptr;
    for (const auto& Context : GEngine->GetWorldContexts())
    {
        if (Context.WorldType == EWorldType::Game) { World = Context.World(); break; }
    }
    if (!World) { return false; }
    AActor* Floor = World->SpawnActor<AActor>();
    FMarketTerrain Terrain;
    FWorldState State;
    auto* Plain = UMaterial::GetDefaultMaterial(MD_Surface);
    auto Introduce = [&](int32 X)
    {
        State.Cells.Add(FIntPoint(X, 0));
        auto& Materials = State.Chunks.FindOrAdd(FIntPoint(2 * X, 0));
        Materials.Init(0, Voxilian::WorldV1::Volume);
        Materials[0] = 7;
        Materials[256] = 4;
        ++State.TerrainRevision;
        Terrain.Sync(*Floor, State, Plain);
    };
    Introduce(0);
    TInlineComponentArray<UProceduralMeshComponent*> First(Floor);
    TestEqual(TEXT("visible face and shadow"), First.Num(), 2);
    Introduce(-3);
    TestEqual(TEXT("two independent cells"), TInlineComponentArray<UProceduralMeshComponent*>(Floor).Num(), 4);
    State.Cells.Remove(FIntPoint(-3, 0));
    State.Chunks.Remove(FIntPoint(-6, 0));
    ++State.TerrainRevision;
    Terrain.Sync(*Floor, State, Plain);
    const TInlineComponentArray<UProceduralMeshComponent*> Kept(Floor);
    TestEqual(TEXT("departed cell releases both meshes"), Kept.Num(), 2);
    for (const auto* Component : First)
    {
        TestTrue(TEXT("retained mesh does not churn"), Component->IsRegistered() && Kept.Contains(Component));
    }
    Floor->Destroy();
    return true;
}

#endif
