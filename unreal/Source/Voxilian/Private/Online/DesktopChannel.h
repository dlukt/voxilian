#pragma once

#include "OnlineClient.h"

namespace Voxilian::Client
{
class FDesktopChannel final : public IChannel
{
public:
    enum class EKind : uint8 { Browser, Socket };
    explicit FDesktopChannel(EKind InKind) : Kind(InKind) {}
    FDesktopChannel(const FDesktopChannel&) = delete;
    FDesktopChannel& operator=(const FDesktopChannel&) = delete;
    ~FDesktopChannel() override { Stop(); }

    bool Start(const FString& Endpoint) override;
    bool Write(TConstArrayView<uint8> Bytes) override;
    ERead Read(TArray<uint8>& Bytes) override;
    void Stop() override;

private:
    bool Flush();
    ERead Extract(TArray<uint8>& Bytes);

    EKind Kind;
    int32 Descriptor = -1;
    int32 Child = -1;
    TArray<uint8> Inbound, Outbound;
};
}
