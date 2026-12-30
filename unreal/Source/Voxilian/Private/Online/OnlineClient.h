#pragma once

#include "Client/ClientSession.h"
#include "Client/LiveWalk.h"

namespace Voxilian::Client
{
enum class ERead : uint8 { Idle, Message, Closed };

// One private channel for the browser broker and one for the WebSocket.
// Each delivery is one JSON event or one complete binary game message.
class IChannel
{
public:
    virtual ~IChannel() = default;
    virtual bool Start(const FString& Endpoint) = 0;
    virtual bool Write(TConstArrayView<uint8> Bytes) = 0;
    virtual ERead Read(TArray<uint8>& Bytes) = 0;
    virtual void Stop() = 0;
};

struct FEndpoints
{
    FString Issuer, Server;
    static FEndpoints FromEnvironment();
    bool Valid() const;
};

enum class EScreen : uint8
{
    Home, Browser, Connecting, Roster, Creating, Joining, Playing, Leaving, SigningOut
};

class FOnlineClient
{
public:
    FOnlineClient(IChannel& InAuth, IChannel& InWorld) : Auth(InAuth), World(InWorld) {}
    void SignIn(const FEndpoints& Target, double Seconds);
    void Tick(double Seconds, TOptional<FWalkInput> Control = {});
    void SignOut();
    void RefreshRoster();
    void EditName() { if (Page == EScreen::Roster) { Status.Reset(); } }
    void Create(const Wire::FCharacterCreate& Character);
    void Enter(uint8 Slot);
    void Leave();
    bool Say(const FString& Text);
    void DismissNotice() { if (Playing()) { Status.Reset(); } }
    FString PurchaseBlock(const FArrowOffer& Seen) const;
    bool BuyArrows(const FArrowOffer& Seen);
    bool OrderPending() const { return Delivery.IsSet(); }

    const FLiveWalk& Walk() const { return Prediction; }
    EScreen Screen() const { return Page; }
    const FString& Notice() const;
    const FClientSession& Session() const { return Client; }
    uint32 RosterVersion() const { return Lists; }
    uint32 Renewals() const { return Renewed; }

private:
    enum class ECommand : uint8 { None, Login, Refresh, Logout };
    void Finish(const FString& Notice);
    void Revoke(const FString& Notice);
    void Command(ECommand Action);
    void Event(TConstArrayView<uint8> Bytes);
    void Token(FString Access, double Lifetime);
    void RetryRenewal();
    void Handle(const Wire::FMessage& Frame);
    void Acknowledge();
    void ClearMotion();
    void CheckOrder();
    bool Playing() const { return Page == EScreen::Playing; }
    bool Free(uint8 Slot) const;
    bool SendFrame(Wire::FMessage& Frame);
    template <typename T = Wire::FEmpty>
    bool Send(Wire::EOp Op, T Value = {})
    {
        Wire::FMessage Frame{Op, 1, 0, 0, {}};
        Frame.Payload.Emplace<T>(MoveTemp(Value));
        return SendFrame(Frame);
    }

    IChannel& Auth;
    IChannel& World;
    FClientSession Client;
    FLiveWalk Prediction;
    struct FOrder
    {
        FMarketPack Expected;
        double CheckAfter;
    };
    TOptional<FOrder> Delivery;
    bool bLeaveRequested = false;
    EScreen Page = EScreen::Home;
    ECommand Pending = ECommand::None;
    FString Status, Server, ReturnNotice;
    double Now = 0, Sample = 0, LastAck = 0;
    double Expires = 0, Renew = 0, AuthLimit = 0, ResponseLimit = 0, ReauthLimit = 0;
    double ProposedExpiry = 0, ProposedRenewal = 0;
    uint32 Unacked = 0, Renewed = 0, Lists = 0;
    bool bRetrying = false;
};
}
