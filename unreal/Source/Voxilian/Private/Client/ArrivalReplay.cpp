#include "ArrivalReplay.h"

#include "FixtureBytes.h"
#include "Misc/FileHelper.h"
#include "Misc/Paths.h"
#include "HAL/FileManager.h"

namespace Voxilian::Client
{
TArray<TArray<uint8>> ReadArrival()
{
#if WITH_EDITOR
    const FString Path = FPaths::ProjectDir() / TEXT("../testdata/replay/saltwind.hex");
#else
    const FString Path = FPaths::ProjectContentDir() / TEXT("WorldData/Saltwind.hex");
#endif
    TArray<uint8> File;
    const int64 Size = IFileManager::Get().FileSize(*Path);
    if (Size < 1 || Size > 1024 * 1024 || !FFileHelper::LoadFileToArray(File, *Path)) { return {}; }

    TArray<TArray<uint8>> Frames;
    int32 Start = 0;
    for (int32 I = 0; I <= File.Num(); ++I)
    {
        if (I != File.Num() && File[I] != '\n') { continue; }
        if (I == Start && I == File.Num()) { break; }
        auto Bytes = DecodeFixtureHex(MakeConstArrayView(File).Slice(Start, I - Start));
        if (Bytes.Num() < 12 || Bytes.Num() > Wire::MaxFrameSize) { return {}; }
        Frames.Add(MoveTemp(Bytes));
        Start = I + 1;
    }
    return Frames;
}
namespace
{
uint32 FrameTick(const TArray<uint8>& Bytes)
{
    // ReadArrival checks the 12-byte minimum before we inspect the header.
    return uint32(Bytes[8]) | uint32(Bytes[9]) << 8 | uint32(Bytes[10]) << 16 | uint32(Bytes[11]) << 24;
}
}

bool FArrivalReplay::Start()
{
    *this = FArrivalReplay();
    Frames = ReadArrival();
    if (Frames.Num() != 303) { return Fail(); }
    Stamp = FrameTick(Frames[0]) - 1u;
    Playback = EPlayback::Running;
    return Advance();
}

void FArrivalReplay::Stop()
{
    *this = FArrivalReplay();
    Client.Close();
}

bool FArrivalReplay::Advance()
{
    if (Playback != EPlayback::Running) { return false; }
    ++Stamp;
    while (Cursor < Frames.Num())
    {
        const auto& Bytes = Frames[Cursor];
        // Unsigned distance accounts for a wrapping clock. Reject backwards
        // timestamps and gaps longer than the entire public recording.
        const uint32 Ahead = FrameTick(Bytes) - Stamp;
        if (Ahead > 20 * 8) { return Fail(); }
        if (Ahead) { break; }
        const uint16 Op = Bytes[0] | (Bytes[1] << 8);
        const auto Direction = Op < 200 ? Wire::EDirection::ClientToServer : Wire::EDirection::ServerToClient;
        if (!Client.Accept(Bytes, Direction)) { return Fail(); }
        ++Cursor;
    }
    if (Cursor == Frames.Num())
    {
        if (!Client.Visible()) { return Fail(); }
        Playback = EPlayback::Complete;
    }
    return true;
}

bool FArrivalReplay::Fail()
{
    Client.Close();
    Playback = EPlayback::Failed;
    return false;
}
}
