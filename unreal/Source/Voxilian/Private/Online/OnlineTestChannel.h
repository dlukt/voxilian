#pragma once

#include "OnlineClient.h"

#if WITH_DEV_AUTOMATION_TESTS && WITH_EDITOR
namespace Voxilian::Client::OnlineTest
{
inline const FEndpoints Loopback{TEXT("http://127.0.0.1:8180/realms/voxilian"), TEXT("ws://127.0.0.1:8080/ws")};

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

inline TArray<uint8> ServerEvent(uint8 Op, uint32 Sequence, const TArray<uint8>& Payload = {})
{
    TArray<uint8> Packet{Op, 0, 1, 0, uint8(Sequence), uint8(Sequence >> 8), 0, 0, 33, 0, 0, 0};
    Packet.Append(Payload);
    return Packet;
}

inline constexpr const char* ShortLogin = R"({"kind":"token","access":"example","seconds":30})";
}

#endif
