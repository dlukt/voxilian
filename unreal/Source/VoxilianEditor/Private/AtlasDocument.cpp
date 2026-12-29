#include "AtlasDocument.h"

#include "Dom/JsonObject.h"
#include "HAL/FileManager.h"
#include "HAL/PlatformProcess.h"
#include "Misc/FileHelper.h"
#include "Misc/Paths.h"
#include "Serialization/JsonSerializer.h"

namespace Voxilian
{
namespace
{
FString Root()
{
    return FPaths::ConvertRelativePathToFull(FPaths::ProjectDir() / TEXT(".."));
}

FString Workspace()
{
    return FPaths::ConvertRelativePathToFull(FPaths::ProjectSavedDir() / TEXT("WorldBuilder"));
}

bool WriteFile(const FString& Path, const FString& Text, bool bReplace)
{
    if (!IFileManager::Get().MakeDirectory(*FPaths::GetPath(Path), true))
    {
        return false;
    }
    const FString Tmp = Path + TEXT(".") + FGuid::NewGuid().ToString() + TEXT(".tmp");
    if (FFileHelper::SaveStringToFile(Text, *Tmp, FFileHelper::EEncodingOptions::ForceUTF8WithoutBOM)
        && IFileManager::Get().Move(*Path, *Tmp, bReplace))
    {
        return true;
    }
    IFileManager::Get().Delete(*Tmp);
    return false;
}

FString Point(const FIntVector& P)
{
    return FString::Printf(TEXT("[%d,%d,%d]"), P.X, P.Y, P.Z);
}

FString Quoted(const FString& Value)
{
    FString Text;
    const auto Writer = TJsonWriterFactory<TCHAR, TCondensedJsonPrintPolicy<TCHAR>>::Create(&Text);
    Writer->WriteValue(Value);
    Writer->Close();
    return Text;
}

using FValues = TArray<TSharedPtr<FJsonValue>>;

FIntVector VectorAt(const FValues& A, int32 First = 0)
{
    return FIntVector(int32(A[First]->AsNumber()), int32(A[First + 1]->AsNumber()), int32(A[First + 2]->AsNumber()));
}
}

FString FAtlas::Serialize(const TArray<FItem>& Items)
{
    TArray<FString> Brushes, Pins;
    for (const FItem& Entry : Items)
    {
        const FString Start = TEXT("{\"name\":") + Quoted(Entry.Name);
        if (Entry.IsPin())
        {
            const FString Relief = Entry.Radius > 0
                ? FString::Printf(TEXT(",\"radius\":%d,\"rise\":%d"), Entry.Radius, Entry.Rise) : FString();
            Pins.Add(Start + TEXT(",\"position\":") + Point(Entry.Min) + TEXT(",\"note\":") + Quoted(Entry.Note) + Relief + TEXT("}"));
        }
        else
        {
            Brushes.Add(Start + TEXT(",\"material\":") + Quoted(Entry.Material)
                + TEXT(",\"min\":") + Point(Entry.Min) + TEXT(",\"max\":") + Point(Entry.Max) + TEXT("}"));
        }
    }
    auto Array = [](const TArray<FString>& Rows) -> FString
    {
        return Rows.IsEmpty() ? FString(TEXT("[]")) : TEXT("[\n    ") + FString::Join(Rows, TEXT(",\n    ")) + TEXT("\n  ]");
    };
    return TEXT("{\n  \"format\": 1,\n  \"world_version\": 1,\n  \"brushes\": ") + Array(Brushes)
        + TEXT(",\n  \"pins\": ") + Array(Pins) + TEXT("\n}\n");
}

// Only called on successful JSON output from the local Go compiler. User
// files are always checked by the strict draft decoder and the server loader.
bool FAtlas::Parse(const FString& Snapshot, FAtlas& Out)
{
    TSharedPtr<FJsonObject> RootObject;
    if (!FJsonSerializer::Deserialize(TJsonReaderFactory<>::Create(Snapshot), RootObject)
        || !RootObject.IsValid() || !RootObject->HasTypedField<EJson::Object>(TEXT("draft")))
    {
        return false;
    }
    for (const TCHAR* Key : {TEXT("min"), TEXT("max"), TEXT("materials"), TEXT("boxes"), TEXT("markers"), TEXT("regions")})
    {
        if (!RootObject->HasTypedField<EJson::Array>(Key))
        {
            return false;
        }
    }
    const auto& Data = RootObject->GetObjectField(TEXT("draft"));
    if (Data->GetIntegerField(TEXT("format")) != 1 || Data->GetIntegerField(TEXT("world_version")) != 1 ||
        RootObject->GetArrayField(TEXT("min")).Num() != 3 || RootObject->GetArrayField(TEXT("max")).Num() != 3)
    {
        return false;
    }
    FAtlas Next;
    Next.Min = VectorAt(RootObject->GetArrayField(TEXT("min")));
    Next.Max = VectorAt(RootObject->GetArrayField(TEXT("max")));
    for (const auto& Value : RootObject->GetArrayField(TEXT("materials")))
    {
        Next.Materials.Add(Value->AsString());
    }
    for (const auto& Value : RootObject->GetArrayField(TEXT("boxes")))
    {
        const auto& A = Value->AsArray();
        if (A.Num() != 7 || !Next.Materials.IsValidIndex(int32(A[0]->AsNumber())))
        {
            return false;
        }
        Next.Blocks.Add({VectorAt(A, 1), VectorAt(A, 4), int32(A[0]->AsNumber())});
    }
    for (const auto& Value : RootObject->GetArrayField(TEXT("markers")))
    {
        const auto& M = Value->AsObject();
        FMarker Marker{M->GetStringField(TEXT("name")), M->GetStringField(TEXT("kind")), VectorAt(M->GetArrayField(TEXT("position")))};
        M->TryGetNumberField(TEXT("radius"), Marker.Radius);
        Next.Markers.Add(MoveTemp(Marker));
    }
    for (const auto& Value : RootObject->GetArrayField(TEXT("regions")))
    {
        const auto& R = Value->AsObject();
        TArray<FString> Flags;
        R->TryGetStringArrayField(TEXT("flags"), Flags);
        FString Info = FString::Join(Flags, TEXT(", "));
        if (R->HasField(TEXT("destination")))
        {
            Info = TEXT("to ") + Point(VectorAt(R->GetArrayField(TEXT("destination"))));
        }
        Next.Regions.Add({R->GetStringField(TEXT("name")), R->GetStringField(TEXT("kind")), Info,
            VectorAt(R->GetArrayField(TEXT("min"))), VectorAt(R->GetArrayField(TEXT("max")))});
    }
    for (const auto& Value : Data->GetArrayField(TEXT("brushes")))
    {
        const auto& B = Value->AsObject();
        Next.Items.Add({B->GetStringField(TEXT("name")), B->GetStringField(TEXT("material")), {},
            VectorAt(B->GetArrayField(TEXT("min"))), VectorAt(B->GetArrayField(TEXT("max")))});
    }
    for (const auto& Value : Data->GetArrayField(TEXT("pins")))
    {
        const auto& P = Value->AsObject();
        const FIntVector Pos = VectorAt(P->GetArrayField(TEXT("position")));
        FItem Pin{P->GetStringField(TEXT("name")), {}, P->GetStringField(TEXT("note")), Pos, Pos + FIntVector(1)};
        P->TryGetNumberField(TEXT("radius"), Pin.Radius);
        P->TryGetNumberField(TEXT("rise"), Pin.Rise);
        Next.Items.Add(MoveTemp(Pin));
    }
    Out = MoveTemp(Next);
    return true;
}

FString FAtlasDocument::DraftDir()
{
    return Root() / TEXT("worldbuilding");
}

TArray<FString> FAtlasDocument::Backups() const
{
    TArray<FString> Found;
    const FString Dir = Workspace() / TEXT("Recovery");
    IFileManager::Get().FindFiles(Found, *(Dir / TEXT("*.json")), true, false);
    for (FString& File : Found) { File = Dir / File; }
    Found.Remove(BackupPath);
    Found.Sort();
    return Found;
}

void FAtlasDocument::ClearBackup()
{
    if (!BackupPath.IsEmpty())
    {
        IFileManager::Get().Delete(*BackupPath);
        BackupPath.Reset();
    }
}

void FAtlasDocument::BackupEdit()
{
    if (!IsDirty())
    {
        ClearBackup();
        return;
    }
    if (BackupPath.IsEmpty())
    {
        // Separate editor sessions can have distinct, unsaved edits.
        BackupPath = Workspace() / TEXT("Recovery") /
            (FPaths::GetBaseFilename(Path) + TEXT(".") + FGuid::NewGuid().ToString() + TEXT(".json"));
    }
    if (!WriteFile(BackupPath, Current, true))
    {
        Fail(TEXT("Recovery copy failed. Save the draft before closing."));
    }
}

bool FAtlasDocument::Restore(const FString& Backup, const FString& Destination)
{
    FAtlasDocument Recovered;
    if (!Backups().Contains(Backup) || FPaths::FileExists(Destination))
    {
        return Fail(TEXT("Recovery file missing or destination already exists."));
    }
    if (!Recovered.Open(Backup) || !Recovered.Save(Destination))
    {
        return Fail(Recovered.Status);
    }
    ClearBackup();
    *this = MoveTemp(Recovered);
    FString Latest;
    if (FFileHelper::LoadFileToString(Latest, *Backup) && Latest.Equals(Current))
    {
        IFileManager::Get().Delete(*Backup);
    }
    Ok(TEXT("Recovered as ") + FPaths::GetCleanFilename(Path) + TEXT(". Original draft unchanged."));
    return true;
}

bool FAtlasDocument::Fail(const FString& Message)
{
    bError = true;
    Status = Message;
    return false;
}

void FAtlasDocument::Ok(const FString& Message)
{
    bError = false;
    Status = Message;
}

bool FAtlasDocument::Compile(const FString& Source, const TCHAR* Mode, FString& Output)
{
    FString Tool = Root() / TEXT("build/world-editor/worldbuild");
#if PLATFORM_WINDOWS
    Tool += TEXT(".exe");
#endif
    if (!FPaths::FileExists(Tool))
    {
        return Fail(TEXT("Build the atlas helper with tools/world_editor.sh build, then reload."));
    }
    const FString Tmp = Workspace() / (FGuid::NewGuid().ToString() + TEXT(".json"));
    if (!WriteFile(Tmp, Source, false))
    {
        return Fail(TEXT("Cannot write the preview in Saved/WorldBuilder."));
    }
    const FString Args = FString::Printf(TEXT("-backend \"%s\" -draft \"%s\" -mode %s -reply"),
        *(Root() / TEXT("backend/voxilian")), *Tmp, Mode);
    int32 Code = -1;
    FString Error;
    // ExecProcess on Linux widens bytes on stdout individually. Use a
    // UTF-8 file so German names and notes survive the round trip.
    const bool bRan = FPlatformProcess::ExecProcess(*Tool, *Args, &Code, nullptr, &Error);
    const FString Reply = Tmp + TEXT(".reply");
    const bool bRead = FFileHelper::LoadFileToString(Output, *Reply);
    IFileManager::Get().Delete(*Reply);
    IFileManager::Get().Delete(*Tmp);
    if (!bRan || !bRead || Code != 0)
    {
        if (bRead && !Output.IsEmpty())
        {
            return Fail(Output.TrimStartAndEnd());
        }
        return Fail(Error.IsEmpty() ? TEXT("Could not run worldbuild.") : Error.TrimStartAndEnd());
    }
    return true;
}

bool FAtlasDocument::Preview(const FString& Source)
{
    FString Json;
    if (!Compile(Source, TEXT("preview"), Json))
    {
        return false;
    }
    if (!FAtlas::Parse(Json, Atlas))
    {
        return Fail(TEXT("Invalid atlas response. Rebuild the world editor tools."));
    }
    Current = FAtlas::Serialize(Atlas.Items);
    return true;
}

bool FAtlasDocument::Open(const FString& File)
{
    FString Text;
    if (IFileManager::Get().FileSize(*File) > 1024 * 1024 || !FFileHelper::LoadFileToString(Text, *File))
    {
        return Fail(TEXT("Cannot open draft or file exceeds 1 MiB."));
    }
    if (!Preview(Text))
    {
        return false;
    }
    ClearBackup();
    Disk = MoveTemp(Text);
    Saved = Current;
    Path = File;
    Undo.Reset();
    Redo.Reset();
    Ok(Backups().IsEmpty() ? TEXT("Classic terrain loaded. Select a feature or draw on the plan.")
        : TEXT("Unsaved work found. Open the draft menu to recover a copy."));
    return true;
}

bool FAtlasDocument::Save(const FString& File)
{
    if (!Ready())
    {
        return Fail(TEXT("Open a valid draft first."));
    }
    const bool bReplace = File.Equals(Path);
    FString Existing;
    if (bReplace && (!FFileHelper::LoadFileToString(Existing, *Path) || !Existing.Equals(Disk)))
    {
        return Fail(TEXT("Draft changed on disk. Save a copy or reload to see the other edits."));
    }
    if ((!bReplace && FPaths::FileExists(File)) || !WriteFile(File, Current, bReplace))
    {
        return Fail(TEXT("Cannot write the draft. Choose a new name for a copy."));
    }
    Saved = Current;
    Disk = Current;
    Path = File;
    ClearBackup();
    Ok(TEXT("Draft saved. The published atlas is unchanged."));
    return true;
}

bool FAtlasDocument::Apply(const TArray<FItem>& Items)
{
    const FString Before = Current;
    const FString After = FAtlas::Serialize(Items);
    if (Before.Equals(After))
    {
        return true;
    }
    if (!Ready() || !Preview(After))
    {
        return false;
    }
    if (Undo.Num() == 64)
    {
        Undo.RemoveAt(0);
    }
    Undo.Add(Before);
    Redo.Reset();
    Ok(TEXT("Preview updated. Check routes before exporting."));
    BackupEdit();
    return true;
}

bool FAtlasDocument::Walk(FIntPoint Start)
{
    FString Godot = FPlatformMisc::GetEnvironmentVariable(TEXT("VOXILIAN_GODOT"));
#if PLATFORM_LINUX
    if (Godot.IsEmpty()) { Godot = TEXT("/usr/bin/godot"); }
#endif
    if (!FPaths::FileExists(Godot))
    {
        return Fail(TEXT("Set VOXILIAN_GODOT to the Godot 4.8 executable and restart the editor."));
    }
    FString Result;
    if (!Ready() || !Compile(Current, TEXT("play"), Result))
    {
        return false;
    }
    // Godot reads this once on startup. A running walk keeps its own copy
    // and cannot mutate the editor draft or the published world.
    const FString Snapshot = Workspace() / TEXT("play.json");
    if (!WriteFile(Snapshot, Result, true))
    {
        return Fail(TEXT("Could not write the Godot snapshot."));
    }
    const FString Args = FString::Printf(
        TEXT("--path \"%s\" --script res://tools/world_preview.gd -- \"%s\" %d %d"),
        *Root(), *Snapshot, Start.X, Start.Y);
    FProcHandle Process = FPlatformProcess::CreateProc(*Godot, *Args, true, false, false, nullptr, 0, *Root(), nullptr);
    if (!Process.IsValid())
    {
        return Fail(TEXT("Could not start Godot. Check VOXILIAN_GODOT."));
    }
    FPlatformProcess::CloseProc(Process);
    Ok(TEXT("Opening Godot with the current draft. PgUp / PgDn visit pins."));
    return true;
}

bool FAtlasDocument::Step(bool bRedo)
{
    auto& From = bRedo ? Redo : Undo;
    auto& To = bRedo ? Undo : Redo;
    const FString Before = Current;
    if (From.IsEmpty() || !Preview(From.Last()))
    {
        return false;
    }
    To.Add(Before);
    From.Pop();
    Ok(bRedo ? TEXT("Edit restored.") : TEXT("Edit undone."));
    BackupEdit();
    return true;
}

bool FAtlasDocument::Check(bool bExport)
{
    FString Result;
    if (!Ready() || !Compile(Current, bExport ? TEXT("layer") : TEXT("check"), Result))
    {
        return false;
    }
    if (bExport)
    {
        const FString File = Workspace() / (FPaths::GetBaseFilename(Path) + TEXT(".toml"));
        if (!WriteFile(File, Result, true))
        {
            return Fail(TEXT("Cannot write the checked layer."));
        }
        Ok(TEXT("Routes OK. Exported Saved/WorldBuilder/") + FPaths::GetCleanFilename(File));
    }
    else
    {
        Ok(Result.TrimStartAndEnd());
    }
    return true;
}
}
