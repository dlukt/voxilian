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
#endif
