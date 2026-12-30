#include "OnlineTestChannel.h"

#if WITH_DEV_AUTOMATION_TESTS && WITH_EDITOR
#include "Client/ArrivalReplay.h"
#include "Misc/AutomationTest.h"
#include "World/WorldV1.h"

namespace Voxilian::Client
{
using namespace OnlineTest;
namespace
{
bool JoinMarket(FTestChannel& Broker, FTestChannel& Socket, FOnlineClient& Game)
{
    const auto Frames = ReadArrival();
    if (Frames.Num() < 255) { return false; }
    Game.SignIn(Loopback, 2.);
    Broker.Event(R"({"kind":"token","access":"example","seconds":300})");
    Socket.Inbox.Add(Frames[0]);
    Socket.Inbox.Add(Frames[2]);
    Game.Tick(3.);
    Game.Enter(0);
    for (int32 I = 4; I <= 254; ++I) { Socket.Inbox.Add(Frames[I]); }
    Game.Tick(5.);
    return Game.Screen() == EScreen::Playing && Game.Session().Visible();
}
}

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FMarketCompanyTest, "Voxilian.Runtime.Online.Market.Company",
    EAutomationTestFlags::EditorContext | EAutomationTestFlags::ProductFilter)

bool FMarketCompanyTest::RunTest(const FString& Parameters)
{
    FTestChannel Broker, Socket;
    FOnlineClient Game(Broker, Socket);
    TestFalse(TEXT("no speech before entry"), Game.Say(TEXT("Hi")));
    if (!TestTrue(TEXT("market ready"), JoinMarket(Broker, Socket, Game))) { return false; }
    const auto* State = Game.Session().Visible();
    TestEqual(TEXT("one other player"), State->Travelers.Num(), 1);
    TestEqual(TEXT("local coat, not an account name"), State->Speaker(3), FString(TEXT("Blue traveler")));
    const int32 Sent = Socket.Sent.Num();
    for (const FString& Text : TArray<FString>{TEXT(" "), TEXT("  /gifts"), TEXT("x\ny"), TEXT("x\u0085y"),
        FString::ChrN(257, TCHAR(0xe9))})
    {
        TestFalse(TEXT("reject before sending"), Game.Say(Text));
    }
    TestEqual(TEXT("no invalid requests"), Socket.Sent.Num(), Sent);
    TestFalse(TEXT("input guidance"), Game.Notice().IsEmpty());
    Game.DismissNotice();
    TestTrue(TEXT("return to play"), Game.Notice().IsEmpty());
    if (!TestTrue(TEXT("send speech"), Game.Say(TEXT("Hé")))) { return false; }
    const auto Request = Wire::DecodeFrame(Socket.Sent.Last(), Wire::EDirection::ClientToServer);
    TestTrue(TEXT("ordinary speech"), Request && Request->Op == Wire::EOp::Say &&
        Request->Payload.Get<Wire::FSay>().Channel == 1 && Request->Payload.Get<Wire::FSay>().Text == TEXT("Hé"));
    TestTrue(TEXT("no local echo"), State->Chat.IsEmpty());
    Socket.Inbox.Add(ServerEvent(209, 254, {1,0,0,0,1,3,0,'H',0xc3,0xa9}));
    Socket.Inbox.Add(ServerEvent(209, 255, {3,0,0,0,1,2,0,'H','i'}));
    Socket.Inbox.Add(ServerEvent(206, 256, {3,0,0,0}));
    Socket.Inbox.Add(ServerEvent(204, 257, {6,0,0,0,1,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0}));
    Game.Tick(6.);
    if (!TestTrue(TEXT("still online"), Game.Session().Visible() == State && Socket.Open)) { return false; }
    TestEqual(TEXT("one replacement"), State->Travelers.Num(), 1);
    TestEqual(TEXT("new local label"), State->Speaker(6), FString(TEXT("Teal traveler")));
    if (!TestEqual(TEXT("only two confirmed messages"), State->Chat.Num(), 2)) { return false; }
    TestEqual(TEXT("own speech"), State->Chat[0].Speaker, FString(TEXT("You")));
    TestEqual(TEXT("UTF-8 preserved"), State->Chat[0].Text, FString(TEXT("Hé")));
    TestEqual(TEXT("history retains original speaker"), State->Chat[1].Speaker, FString(TEXT("Blue traveler")));
    for (int32 I = 0; I < 40; ++I) { Socket.Inbox.Add(ServerEvent(209, 258+I, {6,0,0,0,1,1,0,'x'})); }
    Game.Tick(22.);
    TestTrue(TEXT("speech starts no account deadline"), Game.Screen() == EScreen::Playing);
    TestTrue(TEXT("bounded history"), Game.Session().Visible() && State->Chat.Num() == 32 &&
        State->Chat[0].Speaker == TEXT("Teal traveler"));
    Game.SignOut();
    TestNull(TEXT("no conversation after sign-out"), Game.Session().Visible());
    return true;
}

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FMarketPurchaseTest, "Voxilian.Runtime.Online.Market.Purchase",
    EAutomationTestFlags::EditorContext | EAutomationTestFlags::ProductFilter)

bool FMarketPurchaseTest::RunTest(const FString& Parameters)
{
    FTestChannel Broker, Socket;
    FOnlineClient Game(Broker, Socket);
    if (!TestTrue(TEXT("market ready"), JoinMarket(Broker, Socket, Game))) { return false; }
    const auto* State = Game.Session().Visible();
    const auto Offer = State->Fletcher();
    const auto Before = State->Pack();
    TestTrue(TEXT("offer enabled"), Game.PurchaseBlock(Offer).IsEmpty());
    TestTrue(TEXT("only my pack"), Before.Coins == 500 && Before.Arrows == 0 && Before.bMace);
    TestTrue(TEXT("live, reachable listing"), Offer.Vendor == 2 && Offer.Price == 200 && Offer.Quantity == 20 &&
        Offer.InReach() && Offer.Facing(FRotator(-7., 45., 0.)) && !Offer.Facing(FRotator(0., -90., 0.)));
    auto Stale = Offer;
    ++Stale.Vendor;
    TestFalse(TEXT("do not redirect to a new vendor"), Game.BuyArrows(Stale));
    Stale = Offer;
    ++Stale.Price;
    TestFalse(TEXT("do not accept a changed price"), Game.BuyArrows(Stale));
    TestTrue(TEXT("speech in flight"), Game.Say(TEXT("Hi")));
    const int32 Count = Socket.Sent.Num();
    if (!TestTrue(TEXT("request one lot"), Game.BuyArrows(Offer))) { return false; }
    Game.DismissNotice();
    TestTrue(TEXT("pending feedback survives close"), !Game.Notice().IsEmpty() && !Game.PurchaseBlock(Offer).IsEmpty());
    TestFalse(TEXT("no duplicate while pending"), Game.BuyArrows(Offer));
    TestEqual(TEXT("one order"), Socket.Sent.Num(), Count+1);
    const auto M = Wire::DecodeFrame(Socket.Sent.Last(), Wire::EDirection::ClientToServer);
    const auto* Order = M ? M->Payload.TryGet<Wire::FBuy>() : nullptr;
    TestTrue(TEXT("lot count, not item count"), Order && Order->Vendor == 2 && Order->Listing == 2201 && Order->Qty == 1);
    TestTrue(TEXT("no optimistic change"), Game.OrderPending() && State->Pack().Coins == 500 && !State->Pack().Arrows);

    // A delayed rejection of the earlier speech has no request ID.
    // Reopening the shop must not unlock another purchase.
    Socket.Inbox.Add(ServerEvent(202, 254, {13,0,3,0,'b','a','d'}));
    Game.Tick(6.);
    Game.DismissNotice();
    TestTrue(TEXT("ambiguous error keeps the order locked"), Game.OrderPending() &&
        !Game.PurchaseBlock(Offer).IsEmpty() && !Game.BuyArrows(Offer));
    TestTrue(TEXT("offer safe recovery without copying remote text"), Game.Notice().Contains(TEXT("Characters")) &&
        !Game.Notice().Contains(TEXT("bad")));
    Socket.Inbox.Add(ServerEvent(211, 255, {1,0,23,0,5,0,0,0,2,0,44,1,0,0,0,0,0,0,0,0,0,4,0,'p','a','c','k'}));
    Game.Tick(7.);
    if (!TestTrue(TEXT("partial delivery"), Game.OrderPending() && Game.Session().Visible() &&
        State->Pack().Coins == 300 && !State->Pack().Arrows)) { return false; }
    Socket.Inbox.Add(ServerEvent(202, 256, {11,0,0,0}));
    Game.Tick(7.5);
    TestTrue(TEXT("rate limit during split delivery"), Game.OrderPending() && !Game.BuyArrows(Offer));
    Socket.Inbox.Add(ServerEvent(211, 257, {1,0,23,0,6,0,0,0,0x99,8,20,0,0,0,0,0,0,0,0,0,0,4,0,'p','a','c','k'}));
    Game.Tick(8.);
    Game.Tick(25.);
    if (!TestTrue(TEXT("neither action inherits a roster timeout"), Game.Screen() == EScreen::Playing)) { return false; }
    const auto Now = State->Pack();
    TestTrue(TEXT("confirmed coins, arrows and hand"), !Game.OrderPending() &&
        Game.Notice().Contains(TEXT("confirmed")) && Now.Coins == 300 &&
        Now.Arrows == 20 && Now.bMace);
    TestTrue(TEXT("explicit new order after confirmation"), Game.BuyArrows(Offer));
    Game.Tick(41.);
    TestTrue(TEXT("missing receipt gives advice without unlocking"), Game.OrderPending() &&
        Game.Notice().Contains(TEXT("Characters")) && !Game.BuyArrows(Offer));
    Socket.Inbox.Add(ServerEvent(206, 258, {2,0,0,0}));
    Game.Tick(42.);
    TestTrue(TEXT("withdraw stale offer without clearing order"), Game.Session().Visible() && !State->Fletcher().Vendor &&
        Game.OrderPending() && !Game.BuyArrows(Offer));
    return true;
}

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FMarketReachTest, "Voxilian.Runtime.Online.Market.Reach",
    EAutomationTestFlags::EditorContext | EAutomationTestFlags::ProductFilter)

bool FMarketReachTest::RunTest(const FString& Parameters)
{
    FWorldState World;
    World.Cells = {{0, 0}, {0, -1}};
    World.Chunks.Add({0, -1}, WorldV1::AuthoredChunk({0, -1}, 2));
    World.Entities.Add(1, Wire::FEntity{1,1,0,{0,0,0},0,0});
    World.Entities.Add(2, Wire::FEntity{2,3,2021,{0,0,-1},0,0});
    World.Shops.Add(2, TArray<Wire::FShopListing>{{2201, 200, 20}});
    TestFalse(TEXT("wrong vendor with matching listing"), World.Fletcher().Vendor != 0);
    World.Entities.Add(3, Wire::FEntity{3,3,2022,{0,0,-3000},0,0});
    World.Shops.Add(3, TArray<Wire::FShopListing>{{2101, 50, 2}, {2201, 125, 10}});
    const auto Offer = World.Fletcher();
    TestTrue(TEXT("precise reach and live catalog"), Offer.InReach() && Offer.Price == 125 && Offer.Quantity == 10);
    World.Entities[3].Pos.Z = -3001;
    TestFalse(TEXT("out of reach by a millimetre"), World.Fletcher().InReach());
    World.Entities[3].Pos = {0,0,0};
    TestFalse(TEXT("no aiming through self"), World.Fletcher().Facing(FRotator::ZeroRotator));
    World.Inventory.Add(4, Wire::FInventoryEntry{4,2,500,0,2,0,TEXT("pack")});
    World.Inventory.Add(5, Wire::FInventoryEntry{5,2201,20,0,3,0,TEXT("pack")});
    World.Inventory.Add(6, Wire::FInventoryEntry{6,1,1,200,0,0,TEXT("pack")});
    const auto Pack = World.Pack();
    TestTrue(TEXT("exclude previews, vault and unequipped mace"), !Pack.Coins && !Pack.Arrows && !Pack.bMace);
    return true;
}

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FMarketRenewalTest, "Voxilian.Runtime.Online.Market.Renewal",
    EAutomationTestFlags::EditorContext | EAutomationTestFlags::ProductFilter)

bool FMarketRenewalTest::RunTest(const FString& Parameters)
{
    // A previous gameplay rejection can already be in the socket when
    // the broker returns a fresh token. 202 does not carry a request ID.
    for (const uint8 Code : {6, 11, 12, 13})
    {
        FTestChannel Broker, Socket;
        FOnlineClient Game(Broker, Socket);
        if (!JoinMarket(Broker, Socket, Game)) { return false; }
        Game.Tick(243.);
        TestTrue(TEXT("request while refreshing"), Game.BuyArrows(Game.Session().Visible()->Fletcher()));
        Broker.Event(ShortLogin);
        Socket.Inbox.Add(ServerEvent(202, 254, {Code,0,0,0}));
        Game.Tick(244.);
        Socket.Inbox.Add(ServerEvent(201, 255));
        Game.Tick(245.);
        TestTrue(TEXT("denial before renewal confirmation"), Game.Screen() == EScreen::Playing &&
            Game.Renewals() == 1 && Game.OrderPending() && Game.Session().Visible()->Pack().Coins == 500);
        Game.Tick(265.);
        TestTrue(TEXT("elapsed time cannot prove rejection"), Game.OrderPending() &&
            !Game.BuyArrows(Game.Session().Visible()->Fletcher()));
        Game.Leave();
        Socket.Inbox.Add(ServerEvent(216, 256, {0,0}));
        Game.Tick(266.);
        TestTrue(TEXT("returning to Characters retires the old pack and order"),
            Game.Screen() == EScreen::Roster && !Game.Session().Visible() && !Game.OrderPending());
    }
    FTestChannel Broker, Socket;
    FOnlineClient Game(Broker, Socket);
    if (!JoinMarket(Broker, Socket, Game)) { return false; }
    Game.Tick(243.);
    Broker.Event(ShortLogin);
    Socket.Inbox.Add(ServerEvent(202, 254, {11,0,0,0}));
    Game.Tick(244.);
    Game.Tick(259.);
    Game.Tick(269.);
    TestTrue(TEXT("retry unconfirmed in-world renewal"), Broker.Sent.Num() == 3 && Broker.Verb("refresh"));
    Broker.Event(ShortLogin);
    Socket.Inbox.Add(ServerEvent(201, 255));
    Game.Tick(270.);
    TestTrue(TEXT("successful retry"), Game.Screen() == EScreen::Playing && Game.Renewals() == 1);
    return true;
}
}
#endif
