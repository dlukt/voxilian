#pragma once

#include "ClientSession.h"

namespace Voxilian::Client
{
// One binary frame per line in the public, credential-free Saltwind recording.
TArray<TArray<uint8>> ReadArrival();

enum class EPlayback : uint8 { Stopped, Running, Complete, Failed };

class FArrivalReplay
{
public:
    bool Start();
    void Stop();
    bool Advance();
    const FClientSession& Session() const { return Client; }
    EPlayback Status() const { return Playback; }
    uint32 Tick() const { return Stamp; }
    int32 Consumed() const { return Cursor; }

private:
    bool Fail();
    FClientSession Client;
    EPlayback Playback = EPlayback::Stopped;
    TArray<TArray<uint8>> Frames;
    int32 Cursor = 0;
    uint32 Stamp = 0;
};
}
