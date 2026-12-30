#include "OnlineClient.h"

#include "Containers/StringConv.h"
#include "Dom/JsonObject.h"
#include "HAL/PlatformMisc.h"
#include "Serialization/JsonReader.h"
#include "Serialization/JsonSerializer.h"

namespace Voxilian::Client
{
namespace
{
// Only the local development profile may use cleartext. Both addresses
// come from the player, never from a game packet or a browser redirect.
bool Endpoint(const FString& Value, const FString& Scheme, const FString& Path, bool bLocal)
{
    if (!Value.StartsWith(Scheme, ESearchCase::CaseSensitive) ||
        !Value.EndsWith(Path, ESearchCase::CaseSensitive) || Value.Len() <= Scheme.Len() + Path.Len()) { return false; }
    FString Host = Value.Mid(Scheme.Len(), Value.Len() - Scheme.Len() - Path.Len());
    int32 Colon = INDEX_NONE;
    if (Host.FindChar(':', Colon))
    {
        const FString Port = Host.Mid(Colon + 1);
        if (Port.IsEmpty() || Port.Len() > 5) { return false; }
        for (TCHAR C : Port) { if (C < '0' || C > '9') { return false; } }
        const int32 Number = FCString::Atoi(*Port);
        if (Number < 1 || Number > 65535) { return false; }
        Host.LeftInline(Colon);
    }
    if (bLocal) { return Host == TEXT("127.0.0.1") && Colon != INDEX_NONE; }
    if (Host.IsEmpty() || Host.Len() > 253) { return false; }
    TArray<FString> Parts;
    Host.ParseIntoArray(Parts, TEXT("."), false);
    for (const auto& Part : Parts)
    {
        if (Part.IsEmpty() || Part.Len() > 63 || Part[0] == '-' || Part[Part.Len() - 1] == '-') { return false; }
        for (TCHAR C : Part)
        {
            if (!(C >= 'a' && C <= 'z') && !(C >= 'A' && C <= 'Z') && !(C >= '0' && C <= '9') && C != '-')
            {
                return false;
            }
        }
    }
    return true;
}
constexpr auto Expired = TEXT("Your session expired. Sign in again.");
constexpr auto LocalOnly = TEXT("Signed out on this device. The sign-in server could not confirm revocation.");
}

FEndpoints FEndpoints::FromEnvironment()
{
    FEndpoints Result{FPlatformMisc::GetEnvironmentVariable(TEXT("VOXILIAN_ISSUER")),
        FPlatformMisc::GetEnvironmentVariable(TEXT("VOXILIAN_WS_URL"))};
    if (Result.Issuer.IsEmpty()) { Result.Issuer = TEXT("http://127.0.0.1:8180/realms/voxilian"); }
    if (Result.Server.IsEmpty()) { Result.Server = TEXT("ws://127.0.0.1:8080/ws"); }
    return Result;
}

bool FEndpoints::Valid() const
{
    const bool bLocal = Issuer.StartsWith(TEXT("http://"));
    return Endpoint(Issuer, bLocal ? TEXT("http://") : TEXT("https://"), TEXT("/realms/voxilian"), bLocal) &&
        Endpoint(Server, bLocal ? TEXT("ws://") : TEXT("wss://"), TEXT("/ws"), bLocal);
}

const FString& FOnlineClient::Notice() const
{
    if (Playing() && Delivery && Status.IsEmpty())
    {
        static const FString Waiting = TEXT("Waiting for your pack to update…");
        static const FString Check = TEXT("Order unconfirmed. Re-enter via Characters to check your pack.");
        return Now < Delivery->CheckAfter ? Waiting : Check;
    }
    static const FString Retrying = TEXT("Cannot renew the session. Retrying…");
    return bRetrying && Status.IsEmpty() ? Retrying : Status;
}

void FOnlineClient::RetryRenewal()
{
    // Keep the deadline of the last server-confirmed token. An
    // unaccepted replacement cannot extend the 90-second grace.
    ReauthLimit = ProposedExpiry = ProposedRenewal = 0;
    Renew = Now + FMath::Clamp((Expires + 90. - Now) / 2., 1., 10.);
    bRetrying = true;
}

void FOnlineClient::SignIn(const FEndpoints& Target, double Seconds)
{
    if (Page != EScreen::Home) { return; }
    if (!Target.Valid()) { Finish(TEXT("Check the sign-in and world addresses.")); return; }
    if (!Auth.Start(Target.Issuer)) { Finish(TEXT("Sign-in helper missing. Check the game installation.")); return; }
    Now = Seconds;
    Page = EScreen::Browser;
    Server = Target.Server;
    Status = TEXT("Opening your browser…");
    Command(ECommand::Login);
}

void FOnlineClient::Command(ECommand Action)
{
    const ANSICHAR* Verb = Action == ECommand::Login ? "login" : Action == ECommand::Logout ? "logout" : "refresh";
    Pending = Action;
    AuthLimit = Now + (Action == ECommand::Login ? 182. : 22.);
    if (!Auth.Write({reinterpret_cast<const uint8*>(Verb), FCStringAnsi::Strlen(Verb)}))
    {
        Finish(Action == ECommand::Logout ? LocalOnly : TEXT("The sign-in helper stopped."));
    }
}

void FOnlineClient::Event(TConstArrayView<uint8> Bytes)
{
    const FUTF8ToTCHAR Chars(reinterpret_cast<const ANSICHAR*>(Bytes.GetData()), Bytes.Num());
    const auto Reader = TJsonReaderFactory<>::Create(FString(Chars.Length(), Chars.Get()));
    TSharedPtr<FJsonObject> Object;
    FString Kind;
    if (!FJsonSerializer::Deserialize(Reader, Object) || !Object || !Object->TryGetStringField(TEXT("kind"), Kind))
    {
        Finish(Page == EScreen::SigningOut ? LocalOnly : TEXT("Invalid sign-in response."));
        return;
    }
    // A refresh may already have been in flight when logout was queued.
    // The broker revokes the newest credential. Never open a second socket.
    if (Page == EScreen::SigningOut)
    {
        if (Kind == TEXT("signed_out")) { Finish(ReturnNotice); }
        else if (Kind == TEXT("revocation_failed")) { Finish(LocalOnly); }
        return;
    }
    if (Pending == ECommand::Login && Kind == TEXT("browser"))
    {
        Status = TEXT("Complete sign-in in your browser, then return here.");
        return;
    }
    const ECommand Action = Pending;
    Pending = ECommand::None;
    AuthLimit = 0;
    FString Access;
    double Lifetime = 0;
    if (Action != ECommand::None && Kind == TEXT("token") &&
        Object->TryGetStringField(TEXT("access"), Access) && Object->TryGetNumberField(TEXT("seconds"), Lifetime))
    {
        Token(MoveTemp(Access), Lifetime);
        return;
    }
    if (Action == ECommand::Refresh && (Kind == TEXT("unavailable") || Kind == TEXT("timeout")))
    {
        RetryRenewal();
        return;
    }
    if (Action == ECommand::Refresh) { Finish(Expired); }
    else if (Kind == TEXT("timeout")) { Finish(TEXT("Sign-in timed out. Try again.")); }
    else { Finish(TEXT("Could not sign in. Check your browser and the sign-in server.")); }
}

void FOnlineClient::Token(FString Access, double Lifetime)
{
    if (Access.IsEmpty() || Access.Len() > 8192 || !FMath::IsFinite(Lifetime) || Lifetime < 1 || Lifetime > MAX_int32)
    {
        Finish(Expired);
        return;
    }
    const double Expiry = Now + Lifetime;
    const double Refresh = Expiry - FMath::Min(60., Lifetime / 3.);
    if (Expires > 0)
    {
        ProposedExpiry = Expiry;
        ProposedRenewal = Refresh;
        Send(Wire::EOp::Reauth, Wire::FReauth{MoveTemp(Access)});
        return;
    }
    Expires = Expiry;
    Renew = Refresh;
    if (!World.Start(Server)) { Revoke(TEXT("Could not start the world connection.")); return; }
    Sample = Now;
    Client.OpenLive();
    Page = EScreen::Connecting;
    Status = TEXT("Connecting to the world…");
    Send(Wire::EOp::Hello, Wire::FHello{1, 1, MoveTemp(Access)});
}

void FOnlineClient::SignOut()
{
    if (Page == EScreen::Home || Page == EScreen::SigningOut) { return; }
    if (Page == EScreen::Browser) { Finish(TEXT("Sign-in cancelled.")); return; }
    Revoke(TEXT("Signed out of Voxilian."));
}

void FOnlineClient::Revoke(const FString& Notice)
{
    World.Stop();
    Client.Close();
    ClearMotion();
    Page = EScreen::SigningOut;
    Status = TEXT("Signing out…");
    ReturnNotice = Notice;
    Command(ECommand::Logout);
}

void FOnlineClient::Finish(const FString& Notice)
{
    Auth.Stop();
    World.Stop();
    Client.Close();
    ClearMotion();
    Page = EScreen::Home;
    Status = Notice;
    Server.Reset();
    ReturnNotice.Reset();
    Pending = ECommand::None;
    Expires = Renew = LastAck = AuthLimit = ResponseLimit = ReauthLimit = 0;
    ProposedExpiry = ProposedRenewal = 0;
    Renewed = Unacked = 0;
    bRetrying = false;
}

void FOnlineClient::Tick(double Seconds, TOptional<FWalkInput> Control)
{
    Now = Seconds;
    if (Page == EScreen::Home) { return; }
    if (Page != EScreen::SigningOut && Expires && Now >= Expires + 90.) { Finish(Expired); return; }
    if (AuthLimit && Now >= AuthLimit)
    {
        Finish(Page == EScreen::SigningOut ? LocalOnly : TEXT("Sign-in timed out. Try again."));
        return;
    }
    TArray<uint8> Bytes;
    for (int32 I = 0; I < 4; ++I)
    {
        const ERead Read = Auth.Read(Bytes);
        if (Read == ERead::Idle) { break; }
        if (Read == ERead::Closed)
        {
            Finish(Page == EScreen::SigningOut ? LocalOnly : TEXT("The sign-in helper stopped."));
            return;
        }
        Event(Bytes);
        if (Page == EScreen::Home) { return; }
    }
    if (Page == EScreen::Browser || Page == EScreen::SigningOut) { return; }
    if (ReauthLimit && Now >= ReauthLimit && Client.ExpireAmbiguousRenewal()) { RetryRenewal(); }
    if ((ResponseLimit && Now >= ResponseLimit) || (ReauthLimit && Now >= ReauthLimit))
    {
        Finish(TEXT("The world server did not respond. Sign in again."));
        return;
    }
    if (Pending == ECommand::None && !ReauthLimit && Now >= Renew && Client.Phase() != EPhase::Connected)
    {
        Command(ECommand::Refresh);
        if (Page == EScreen::Home) { return; }
    }
    // Bound the work on a game tick independently of frame rate.
    for (int32 I = 0; I < 384; ++I)
    {
        const ERead Read = World.Read(Bytes);
        if (Read == ERead::Idle) { break; }
        if (Read == ERead::Closed) { Finish(TEXT("Connection lost. Sign in again.")); return; }
        Wire::FMessage Frame;
        if (!Client.Accept(Bytes, Wire::EDirection::ServerToClient, &Frame))
        {
            Finish(TEXT("Incomplete or unsupported world data. Check the game version."));
            return;
        }
        Sample = Now;
        Handle(Frame);
        if (Page == EScreen::Home || Page == EScreen::SigningOut) { return; }
        if (Playing() && (++Unacked >= 64 || Frame.Op == Wire::EOp::WorldReady)) { Acknowledge(); }
        if (Page == EScreen::Home) { return; }
    }
    if (Playing())
    {
        const FWalkInput Stop{0, Prediction.Current().Yaw};
        const auto Move = Prediction.Advance(*Client.Visible(), bLeaveRequested ? Stop : Control.Get(Stop), Now);
        if (Move && !Send(Wire::EOp::Move, *Move)) { return; }
        if (bLeaveRequested && !Prediction.Moving()) { Leave(); }
    }
    if (Now - LastAck >= .05) { Acknowledge(); }
}
}
