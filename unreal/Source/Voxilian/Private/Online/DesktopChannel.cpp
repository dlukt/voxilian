#include "DesktopChannel.h"

#include "Containers/StringConv.h"
#include "HAL/PlatformProcess.h"
#include "Misc/Paths.h"

#if PLATFORM_LINUX
#include <fcntl.h>
#include <signal.h>
#include <spawn.h>
#include <sys/socket.h>
#include <sys/wait.h>
#include <unistd.h>
#endif

namespace Voxilian::Client
{
namespace
{
constexpr int32 EventLimit = 16384;
constexpr int32 QueueLimit = 262144;

#if PLATFORM_LINUX
bool Spawn(const FString& Endpoint, bool bBrowser, int& Parent, int& Child)
{
#if WITH_EDITOR
    const FString Location = FPaths::ProjectDir() / TEXT("../build/world-editor/voxilian-auth");
#else
    const FString Location = FString(FPlatformProcess::BaseDir()) / TEXT("voxilian-auth");
#endif
    const FTCHARToUTF8 Path(*FPaths::ConvertRelativePathToFull(Location));
    const FTCHARToUTF8 Address(*Endpoint);
    ANSICHAR Browser[] = "--browser", Socket[] = "--socket";
    auto* Executable = const_cast<ANSICHAR*>(Path.Get());
    auto* Target = const_cast<ANSICHAR*>(Address.Get());
    ANSICHAR* Args[] = {Executable, bBrowser ? Target : Socket, bBrowser ? Browser : Target, nullptr};

    // Anonymous duplex stream. Keep each helper's credentials and game
    // packets out of inherited descriptors, command lines and log pipes.
    int Pair[2];
    if (socketpair(AF_UNIX, SOCK_STREAM | SOCK_CLOEXEC, 0, Pair) != 0) { return false; }
    for (int& FD : Pair)
    {
        if (FD <= STDERR_FILENO)
        {
            const int Moved = fcntl(FD, F_DUPFD_CLOEXEC, STDERR_FILENO + 1);
            if (Moved == -1) { close(Pair[0]); close(Pair[1]); return false; }
            close(FD);
            FD = Moved;
        }
    }
    posix_spawn_file_actions_t Actions;
    bool bSpawned = false;
    if (posix_spawn_file_actions_init(&Actions) == 0)
    {
        bSpawned = posix_spawn_file_actions_adddup2(&Actions, Pair[1], STDIN_FILENO) == 0 &&
            posix_spawn_file_actions_adddup2(&Actions, Pair[1], STDOUT_FILENO) == 0 &&
            posix_spawn_file_actions_addopen(&Actions, STDERR_FILENO, "/dev/null", O_WRONLY, 0) == 0 &&
            posix_spawn(&Child, Executable, &Actions, nullptr, Args, environ) == 0;
        posix_spawn_file_actions_destroy(&Actions);
    }
    close(Pair[1]);
    if (!bSpawned) { close(Pair[0]); Child = -1; return false; }
    Parent = Pair[0];
    return true;
}
#endif
}

bool FDesktopChannel::Start(const FString& Endpoint)
{
    Stop();
#if PLATFORM_LINUX
    return Spawn(Endpoint, Kind == EKind::Browser, Descriptor, Child);
#else
    return false;
#endif
}

void FDesktopChannel::Stop()
{
#if PLATFORM_LINUX
    if (Descriptor >= 0)
    {
        shutdown(Descriptor, SHUT_RDWR);
        close(Descriptor);
        Descriptor = -1;
    }
    if (Child > 0)
    {
        int Result;
        do { Result = waitpid(Child, nullptr, WNOHANG); } while (Result < 0 && errno == EINTR);
        if (Result == 0)
        {
            // Only our unreaped child. Never signal the user's browser.
            kill(Child, SIGKILL);
            while (waitpid(Child, nullptr, 0) < 0 && errno == EINTR) {}
        }
        Child = -1;
    }
#endif
    Inbound.Empty();
    Outbound.Empty();
}

bool FDesktopChannel::Flush()
{
#if PLATFORM_LINUX
    if (Descriptor < 0) { return false; }
    while (!Outbound.IsEmpty())
    {
        const auto Count = send(Descriptor, Outbound.GetData(), Outbound.Num(), MSG_DONTWAIT | MSG_NOSIGNAL);
        if (Count < 0 && (errno == EAGAIN || errno == EINTR)) { break; }
        if (Count <= 0) { return false; }
        Outbound.RemoveAt(0, int32(Count), EAllowShrinking::No);
    }
    return true;
#else
    return false;
#endif
}

bool FDesktopChannel::Write(TConstArrayView<uint8> Bytes)
{
    const int32 Size = Bytes.Num();
    if (Size < 1 || Size > Wire::MaxFrameSize || Outbound.Num() + Size + 4 > QueueLimit) { return false; }
    if (Kind == EKind::Browser)
    {
        if (Size > 32 || Bytes.Contains('\n')) { return false; }
        Outbound.Append(Bytes.GetData(), Size);
        Outbound.Add('\n');
    }
    else
    {
        if (Size < 12) { return false; }
        for (int32 I = 0; I < 4; ++I) { Outbound.Add(uint8(Size >> (8 * I))); }
        Outbound.Append(Bytes.GetData(), Size);
    }
    return Flush();
}

ERead FDesktopChannel::Extract(TArray<uint8>& Bytes)
{
    if (Kind == EKind::Browser)
    {
        const int32 Size = Inbound.IndexOfByKey(uint8('\n'));
        if (Size == INDEX_NONE) { return Inbound.Num() > EventLimit ? ERead::Closed : ERead::Idle; }
        if (!Size || Size > EventLimit) { return ERead::Closed; }
        Bytes.Reset(Size);
        Bytes.Append(Inbound.GetData(), Size);
        Inbound.RemoveAt(0, Size + 1, EAllowShrinking::No);
    }
    else
    {
        if (Inbound.Num() < 4) { return ERead::Idle; }
        uint32 Size = 0;
        for (int32 I = 0; I < 4; ++I) { Size |= uint32(Inbound[I]) << (8 * I); }
        if (Size < 12 || Size > Wire::MaxFrameSize) { return ERead::Closed; }
        if (Inbound.Num() < 4 + int32(Size)) { return ERead::Idle; }
        Bytes.Reset(Size);
        Bytes.Append(Inbound.GetData() + 4, Size);
        Inbound.RemoveAt(0, 4 + int32(Size), EAllowShrinking::No);
    }
    return ERead::Message;
}

ERead FDesktopChannel::Read(TArray<uint8>& Bytes)
{
#if PLATFORM_LINUX
    if (!Flush()) { return ERead::Closed; }
    for (;;)
    {
        const ERead Result = Extract(Bytes);
        if (Result != ERead::Idle) { return Result; }
        uint8 Buffer[8192];
        const auto Count = recv(Descriptor, Buffer, sizeof(Buffer), MSG_DONTWAIT);
        if (Count < 0 && (errno == EAGAIN || errno == EINTR)) { return ERead::Idle; }
        if (Count <= 0) { return ERead::Closed; }
        Inbound.Append(Buffer, int32(Count));
    }
#else
    return ERead::Closed;
#endif
}
}
