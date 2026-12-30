#include "OnlineClient.h"

namespace Voxilian::Client
{
namespace
{
// Never forward peer-supplied error text to widgets or logs.
const TCHAR* Declined(uint16 Code)
{
    switch (Code)
    {
    case 1: return TEXT("That action is unavailable right now.");
    case 2: return TEXT("Check the game version and try again.");
    case 3: return TEXT("Your session expired. Sign in again.");
    case 4: return TEXT("Your account entered the world elsewhere.");
    case 5: return TEXT("That character is already in use.");
    case 6: return TEXT("The server is busy. Please try again.");
    case 7: return TEXT("That name is taken. Try another.");
    case 8: return TEXT("That slot is occupied. Refresh the list.");
    case 9: return TEXT("Check your attribute points.");
    case 10: return TEXT("Check your starting abilities.");
    case 11: return TEXT("Wait a moment and try again.");
    default: return TEXT("The server declined this request.");
    }
}
}

bool FOnlineClient::SendFrame(Wire::FMessage& Frame)
{
    Frame.Seq = Client.NextClientSeq();
    Frame.Tick = Client.ServerTick() + uint32(uint64(FMath::Max(0., Now - Sample) * 20.));
    const auto Bytes = Wire::EncodeRequest(Frame);
    if (Bytes.IsEmpty() || !Client.Accept(Bytes, Wire::EDirection::ClientToServer) || !World.Write(Bytes))
    {
        Finish(TEXT("Could not send game data. Sign in again."));
        return false;
    }
    if (Frame.Op == Wire::EOp::Reauth) { ReauthLimit = Now + 15.; }
    else if (Frame.Op != Wire::EOp::Ack) { ResponseLimit = Now + 15.; }
    return true;
}

void FOnlineClient::Acknowledge()
{
    if (Playing() && Unacked && Send(Wire::EOp::Ack, Wire::FAck{Client.LastServerSeq()}))
    {
        LastAck = Now;
        Unacked = 0;
    }
}

void FOnlineClient::Handle(const Wire::FMessage& Frame)
{
    using Wire::EOp;
    switch (Frame.Op)
    {
    case EOp::Welcome:
        Send(EOp::CharacterList);
        break;
    case EOp::ReauthOK:
        if (!ReauthLimit) { Finish(TEXT("Unexpected renewal response.")); return; }
        ++Renewed;
        Expires = ProposedExpiry;
        Renew = ProposedRenewal;
        ReauthLimit = ProposedExpiry = ProposedRenewal = 0;
        bRetrying = false;
        break;
    case EOp::Error:
    {
        const uint16 Code = Frame.Payload.Get<Wire::FError>().Code;
        if (ReauthLimit && !Client.AwaitingRenewal())
        {
            if (Code == 6 || Code == 11) { RetryRenewal(); }
            else { Finish(Declined(Code)); }
            return;
        }
        if (Code == 3 || Code == 4 || Client.Phase() == EPhase::Connected || Page == EScreen::Leaving)
        {
            Finish(Declined(Code));
            return;
        }
        Status = Declined(Code);
        if (Client.Phase() == EPhase::Authenticated)
        {
            Page = EScreen::Roster;
            ResponseLimit = 0;
        }
        break;
    }
    case EOp::CharacterListResult:
        ++Lists;
        Page = EScreen::Roster;
        Status.Reset();
        ResponseLimit = 0;
        break;
    case EOp::CharacterOp:
    {
        const auto& Result = Frame.Payload.Get<Wire::FCharacterOp>();
        if (!Result.Ok)
        {
            Page = EScreen::Roster;
            Status = Result.Operation == 1 ? TEXT("Check the name and try again.") : TEXT("Refresh the character list.");
            ResponseLimit = 0;
        }
        else if (Result.Operation == 1) { Send(EOp::CharacterList); }
        else { ResponseLimit = Now + 15.; }
        break;
    }
    case EOp::CellSnapshot:
    case EOp::ChunkFragment:
        if (Client.Phase() == EPhase::Staging) { ResponseLimit = Now + 15.; }
        break;
    case EOp::WorldReady:
        Page = EScreen::Playing;
        Status.Reset();
        ResponseLimit = 0;
        break;
    default: break;
    }
}

void FOnlineClient::RefreshRoster()
{
    if (Page != EScreen::Roster) { return; }
    Page = EScreen::Connecting;
    Status = TEXT("Checking your characters…");
    Send(Wire::EOp::CharacterList);
}

bool FOnlineClient::Free(uint8 Slot) const
{
    for (const auto& Entry : Client.Roster()) { if (Entry.Slot == Slot) { return false; } }
    return true;
}

void FOnlineClient::Create(const Wire::FCharacterCreate& Character)
{
    if (Page != EScreen::Roster || Character.Slot > 1 || !Free(Character.Slot)) { return; }
    if (Character.Name.Len() < 3 || Character.Name.Len() > 128)
    {
        Status = TEXT("Use 3–16 letters, numbers, spaces, apostrophes or hyphens.");
        return;
    }
    Page = EScreen::Creating;
    Status = TEXT("Creating your character…");
    Send(Wire::EOp::CharacterCreate, Character);
}

void FOnlineClient::Enter(uint8 Slot)
{
    if (Page != EScreen::Roster || Slot > 1 || Free(Slot)) { return; }
    Page = EScreen::Joining;
    Status = TEXT("Entering Saltwind…");
    Send(Wire::EOp::EnterWorld, Wire::FSlot{Slot});
}

void FOnlineClient::Leave()
{
    if (!Playing()) { return; }
    Acknowledge();
    if (!Playing()) { return; }
    Page = EScreen::Leaving;
    Status = TEXT("Saving your character…");
    if (Send(Wire::EOp::LeaveWorld)) { Send(Wire::EOp::CharacterList); }
}
}
