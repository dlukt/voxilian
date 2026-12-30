#include "SaltwindGame.h"
#include "SaltwindFigure.h"

#include "CanvasItem.h"
#include "Engine/Canvas.h"
#include "Engine/World.h"
#include "Misc/CommandLine.h"
#include "Engine/Engine.h"
#include "Engine/Font.h"
#include "Fonts/SlateFontInfo.h"

namespace
{
const FLinearColor PanelInk(.008f, .021f, .026f, .94f);
const FLinearColor Paper(.98f, .92f, .78f);
const FLinearColor Gilt(.97f, .66f, .26f);
const FLinearColor Sea(.42f, .83f, .76f);
const FLinearColor Mist(.65f, .76f, .74f);

struct FLabel : FCanvasTextItem
{
    FLabel(const FString& Text, float Size, FLinearColor Color, bool bBold)
        : FCanvasTextItem(FVector2D::ZeroVector, FText::FromString(Text),
            FSlateFontInfo(GEngine->GetLargeFont(), Size * .75f, bBold ? TEXT("Bold") : TEXT("Regular")), Color) {}
    FVector2D Measure() const { return GetTextSize(1.f); }
};

// The canvas already applies the platform safe area. Work in virtual
// units and rasterize type at the final pixel size.
struct FDisplay
{
    AHUD& HUD;
    UCanvas& Surface;
    float Scale;
    float W, H;

    void Box(float X, float Y, float Width, float Height, FLinearColor Color = PanelInk) const
    {
        HUD.DrawRect(Color, X * Scale, Y * Scale, Width * Scale, Height * Scale);
    }
    void Stroke(float X, float Y, float X2, float Y2, FLinearColor Color, float Width = 2.f) const
    {
        HUD.DrawLine(X * Scale, Y * Scale, X2 * Scale, Y2 * Scale, Color, FMath::Max(1.f, Width * Scale));
    }
    void Text(float X, float Y, const FString& Value, float Size, FLinearColor Color = Paper,
        bool bBold = false, float Anchor = 0.f, float Limit = 0.f) const
    {
        if (Value.IsEmpty() || !GEngine->GetLargeFont()) { return; }
        FLabel Item(Value, Scale * Size, Color, bBold);
        FVector2D Extent = Item.Measure();
        if (Limit > 0 && Extent.X > Limit * Scale)
        {
            Item.Scale = FVector2D(Limit * Scale / Extent.X);
            Extent *= Item.Scale;
        }
        Item.Position = FVector2D(FMath::RoundToFloat(X * Scale - Anchor * Extent.X),
            FMath::RoundToFloat(Y * Scale - .5 * Extent.Y));
        Surface.DrawItem(Item);
    }

    void Rose(float X, float Y, float Radius) const
    {
        for (int32 I = 0; I < 8; ++I)
        {
            const double Angle = UE_DOUBLE_PI * .25 * I;
            const float DX = FMath::Cos(Angle), DY = FMath::Sin(Angle);
            const float R = I % 2 ? Radius * .64f : Radius;
            Stroke(X - DY * R * .18f, Y + DX * R * .18f, X + DX * R, Y + DY * R, Gilt);
            Stroke(X + DX * R, Y + DY * R, X + DY * R * .18f, Y - DX * R * .18f, Gilt);
        }
    }

    void Loading(const Voxilian::Client::FArrivalReplay& Recording) const
    {
        Box(0, 0, W, H, FLinearColor(.006f, .017f, .022f));
        const float X = W / 2, Y = H / 2;
        const FLinearColor Faint(.035f, .085f, .094f);
        for (int32 I = -4; I <= 4; ++I)
        {
            Stroke(X + 72 * I, Y - 180, X + 72 * I, Y + 180, Faint, 1);
            Stroke(X - 288, Y + 45 * I, X + 288, Y + 45 * I, Faint, 1);
        }
        Box(X - 236, Y - 144, 472, 288, PanelInk);
        Rose(X, Y - 82, 36);
        Text(X, Y - 8, TEXT("Saltwind"), 50, Paper, true, .5);
        if (Recording.Status() == Voxilian::Client::EPlayback::Stopped)
        {
            Text(X, Y + 56, TEXT("Replay stopped"), 25, Mist, true, .5);
            return;
        }
        if (Recording.Status() == Voxilian::Client::EPlayback::Failed)
        {
            Text(X, Y + 56, TEXT("Could not read the recorded arrival."), 22, Gilt, false, .5);
            return;
        }
        const int32 Count = Recording.Session().StagedChunks();
        const int32 Total = Recording.Session().StagedCells() * 4;
        for (int32 I = 0; I < Total / 4; ++I)
        {
            Box(X + (I - Total / 8) * 8 - 3, Y + 54, 6, 8, I * 4 < Count ? Sea : Faint);
        }
        Text(X, Y + 98, FString::Printf(TEXT("Receiving terrain    %d / %d"), Count, Total), 20, Mist, false, .5);
    }
};
}

void ASaltwindHUD::BeginPlay()
{
    Super::BeginPlay();
    FParse::Value(FCommandLine::Get(), TEXT("ArrivalUIScale="), FontScale);
    FontScale = FMath::IsFinite(FontScale) ? FMath::Clamp(FontScale, 1.f, 2.f) : 1.f;
}

void ASaltwindHUD::Refresh(const Voxilian::Client::FWorldState* State)
{
    Labels.Reset();
    Character.Reset();
    Vitals.Reset();
    Hand.Reset();
    Pack.Reset();
    if (!State) { return; }
    Character = FString::Printf(TEXT("%s    /    Level %d"), *State->Name, State->Level);
    if (const auto* Stats = State->Stats.Find(State->Self))
    {
        const auto* Health = Stats->Find(1);
        const auto* Mana = Stats->Find(2);
        if (Health && Mana)
        {
            Vitals = FString::Printf(TEXT("HP  %d / %d        Mana  %d / %d"),
                Health->Value, Health->Max, Mana->Value, Mana->Max);
        }
    }
    for (const auto& Pair : State->Inventory)
    {
        const auto& Item = Pair.Value;
        if (Item.Location != 0) { continue; }
        if (Item.Slot == TEXT("hand") && Item.Proto == 1) { Hand = TEXT("Mace"); }
        if (Item.Slot == TEXT("pack") && Item.Proto == 2) { Pack = FString::Printf(TEXT("%d coins"), Item.Qty); }
    }
    for (const auto& Pair : State->Entities)
    {
        const auto& Person = Pair.Value;
        if (Pair.Key == State->Self) { Labels.Add(Pair.Key, State->Name); }
        else if (Person.Kind == 1) { Labels.Add(Pair.Key, TEXT("Visitor")); }
        else if (Person.Proto == 2022) { Labels.Add(Pair.Key, TEXT("Fletcher")); }
    }
}

void ASaltwindHUD::DrawHUD()
{
    Super::DrawHUD();
    const auto* Mode = GetWorld()->GetAuthGameMode<ASaltwindGameMode>();
    if (!Canvas || !Mode || Canvas->SizeX < 1 || Canvas->SizeY < 1) { return; }

    const float Width = Canvas->SizeX, Height = Canvas->SizeY;
    const float Fit = FMath::Min(Width / 1920.f, Height / 1080.f);
    const float Scale = FMath::Min(FMath::Max(.78f, Fit) * FontScale,
        FMath::Min(Width / 880.f, Height / 510.f));
    const FDisplay D{*this, *Canvas, Scale, Width / Scale, Height / Scale};
    const auto& Replay = Mode->Recording();
    const bool bFinished = Replay.Status() == Voxilian::Client::EPlayback::Complete;
    const bool bPlaying = Replay.Session().Visible() != nullptr;
    if (!bPlaying) { D.Loading(Replay); }

    const bool bCompact = D.H < 720 || D.W < 1130;
    const float Edge = bCompact ? 13 : 26;
    const float Right = D.W - Edge;
    const FString Status = bFinished ? TEXT("Complete") :
        Replay.Status() == Voxilian::Client::EPlayback::Failed ? TEXT("Unavailable") :
        Replay.Status() == Voxilian::Client::EPlayback::Stopped ? TEXT("Stopped") :
        Mode->IsReplayPaused() ? TEXT("Paused") : TEXT("Playing");
    if (bCompact)
    {
        D.Box(Edge, Edge, 193, 46);
        D.Rose(Edge + 24, Edge + 23, 16);
        D.Text(Edge + 54, Edge + 23, TEXT("SALTWIND"), 21, Paper, true);
        D.Box(Right - 217, Edge, 217, 46);
        D.Text(Right - 14, Edge + 23, TEXT("Offline  /  ") + Status, 19, Gilt, true, 1);
    }
    else
    {
        D.Box(Edge, Edge, 275, 76);
        D.Rose(Edge + 39, Edge + 38, 22);
        D.Text(Edge + 78, Edge + 25, TEXT("SALTWIND"), 23, Paper, true);
        D.Text(Edge + 78, Edge + 52, TEXT("Market square"), 19, Sea);
        D.Box(Right - 245, Edge, 245, 76);
        D.Text(Right - 20, Edge + 24, TEXT("OFFLINE REPLAY"), 19, Gilt, true, 1);
        D.Text(Right - 20, Edge + 53, Status, 21, Paper, false, 1);
    }

    if (bPlaying)
    {
        const float Bottom = D.H - Edge;
        const float PanelHeight = bCompact ? 64 : 96;
        D.Box(Edge, Bottom - PanelHeight, 316, PanelHeight);
        D.Box(Edge, Bottom - PanelHeight, 4, PanelHeight, Sea);
        D.Text(Edge + 24, Bottom - PanelHeight * .67f, Character, bCompact ? 19 : 24, Paper, true, 0, 269);
        D.Text(Edge + 24, Bottom - PanelHeight * .30f, Vitals, bCompact ? 18 : 20, Sea, false, 0, 269);
        if (!Hand.IsEmpty() || !Pack.IsEmpty())
        {
            if (bCompact)
            {
                D.Box(Right - 300, Bottom - 64, 300, 64);
                D.Box(Right - 300, Bottom - 64, 4, 64, Gilt);
                D.Text(Right - 280, Bottom - 43, TEXT("PRIVATE INVENTORY"), 17, Gilt, true);
                D.Text(Right - 280, Bottom - 19, Hand + TEXT("    /    ") + Pack, 20, Paper, true, 0, 265);
            }
            else
            {
                D.Box(Right - 300, Bottom - 119, 300, 119);
                D.Box(Right - 300, Bottom - 119, 4, 119, Gilt);
                D.Text(Right - 276, Bottom - 95, TEXT("PRIVATE INVENTORY"), 18, Gilt, true);
                D.Text(Right - 276, Bottom - 58, TEXT("Hand"), 20, Mist);
                D.Text(Right - 24, Bottom - 58, Hand, 21, Paper, true, 1, 150);
                D.Text(Right - 276, Bottom - 26, TEXT("Pack"), 20, Mist);
                D.Text(Right - 24, Bottom - 26, Pack, 21, Paper, true, 1, 150);
            }
        }
        // Direct labels stay legible in shade. Raise a passing visitor's
        // label while it crosses one of the two stationary people.
        TArray<FVector2D, TInlineAllocator<3>> Placed;
        for (const auto& Pair : Labels)
        {
            const ASaltwindFigure* Actor = Mode->Figure(Pair.Key);
            if (!Actor) { continue; }
            const FVector Screen = Project(Actor->GetActorLocation() + FVector(0, 0, 191));
            if (Screen.Z <= 0.) { continue; }
            const float Span = bCompact ? 108 : 136;
            const float Top = bCompact ? 85 : 128;
            float X = FMath::Clamp(float(Screen.X / Scale), 78.f, D.W - 78.f);
            float Y = FMath::Max(Top, float(Screen.Y / Scale) - 25);
            for (const auto& Pos : Placed)
            {
                if (FMath::Abs(X - Pos.X) >= Span + 6 || FMath::Abs(Y - Pos.Y) >= 41) { continue; }
                if (Pos.Y >= Top + 44) { Y = Pos.Y - 44; }
                else { X = Pos.X + (Pos.X < D.W / 2 ? Span + 6 : -Span - 6); }
            }
            Placed.Emplace(X, Y);
            D.Box(X - Span / 2, Y - 18, Span, 36);
            D.Text(X, Y, Pair.Value, 20, Pair.Key == 1 ? Sea : Paper, true, .5f, Span - 16);
        }
    }
    const float X = D.W / 2;
    const float Y = bCompact && bPlaying ? Edge + 23 : D.H - 50;
    if (Replay.Status() == Voxilian::Client::EPlayback::Running)
    {
        const TCHAR* Play = Mode->IsReplayPaused() ? TEXT("Resume") : TEXT("Pause");
        const auto Help = FString::Printf(TEXT("Space  %s      .  Step      X  Stop      R  Restart"), Play);
        D.Box(X - 200, Y - 23, 400, 46);
        D.Text(X, Y, Help, 19, Mist, true, .5f, 372);
    }
    else
    {
        D.Box(X - 88, Y - 23, 176, 46);
        D.Text(X, Y, TEXT("R   Restart"), 20, Gilt, true, .5f);
    }
}
