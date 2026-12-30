#pragma once

#if WITH_DEV_AUTOMATION_TESTS
#include "Client/ClientSession.h"
#include "Misc/CommandLine.h"
#include "Misc/Parse.h"

namespace Voxilian::Client
{
// Only the fixed, public recording may be compared with the Godot report.
class FArrivalAudit
{
public:
    bool ReadPackets() const;
    void Observe(const FString& Label, const FClientSession& Session) const;

private:
    bool bEnabled = FParse::Param(FCommandLine::Get(), TEXT("SaltwindAudit"));
};
}
#endif
