#include "AccountPanel.h"

#include "OnlineGame.h"
#include "PanelStyle.h"
#include "Widgets/Input/SEditableTextBox.h"
#include "Widgets/Layout/SBorder.h"
#include "Widgets/Layout/SBox.h"
#include "Widgets/Layout/SScrollBox.h"
#include "Widgets/SBoxPanel.h"
#include "Widgets/SOverlay.h"

namespace Voxilian::Client
{
using namespace PanelStyle;

namespace
{
TSharedRef<SBorder> MarketCard(const TSharedRef<SWidget>& Body, FMargin Pad, float Opacity = .94f)
{
    return SNew(SBorder).BorderImage(FCoreStyle::Get().GetBrush(TEXT("WhiteBrush")))
        .BorderBackgroundColor(Night.CopyWithNewOpacity(Opacity)).Padding(Pad)[Body];
}

FString ChannelName(const FChatLine& Line)
{
    switch (Line.Channel)
    {
    case 0: return TEXT("World");
    case 2: return Line.Speaker + TEXT("  /  Yell");
    case 4: return Line.Speaker + TEXT("  /  Group");
    case 6: return Line.Speaker + TEXT("  /  Emote");
    default: return Line.Speaker;
    }
}
}

const FWorldState* SAccountPanel::World() const
{
    return Mode.IsValid() ? Mode->Account().Session().Visible() : nullptr;
}

FText SAccountPanel::Details() const
{
    const auto* State = World();
    if (!State) { return {}; }
    return FText::FromString(FString::Printf(TEXT("%s    /    %lld coins"), *State->Name, State->Pack().Coins));
}

FText SAccountPanel::Pack() const
{
    const auto* State = World();
    if (!State) { return {}; }
    const auto Items = State->Pack();
    return FText::FromString(FString::Printf(TEXT("%lld arrows    /    %s"), Items.Arrows,
        Items.bMace ? TEXT("Mace equipped") : TEXT("No mace in hand")));
}

FText SAccountPanel::Company() const
{
    const auto* State = World();
    if (!State) { return {}; }
    int32 Count = 0;
    const auto& Self = State->Entities.FindChecked(State->Self);
    double Nearest = TNumericLimits<double>::Max();
    uint32 Who = 0;
    for (const auto& Pair : State->Travelers)
    {
        if (!State->InView(Pair.Key)) { continue; }
        ++Count;
        const double D = FVector::Dist(FVector(Self.Pos), FVector(State->Entities.FindChecked(Pair.Key).Pos)) / 1000.;
        if (D < Nearest || (D == Nearest && Pair.Key < Who)) { Nearest = D; Who = Pair.Key; }
    }
    if (!Count) { return FText::FromString(TEXT("No other players in view")); }
    const FString Others = Count > 1 ? FString::Printf(TEXT("    +%d more"), Count - 1) : TEXT("");
    return FText::FromString(FString::Printf(TEXT("%s    %.1f m%s"), *State->Speaker(Who), Nearest, *Others));
}

FText SAccountPanel::Direction() const
{
    if (!World() || !Mode->Controls()) { return {}; }
    const auto Target = World()->Fletcher();
    if (!Target.Vendor) { return FText::FromString(TEXT("Fletcher out of view")); }
    const FRotator View = Mode->Controls()->View();
    const double Turn = FRotator::NormalizeAxis(Target.Offset.Rotation().Yaw - View.Yaw);
    FString Cue;
    if (Target.Facing(View)) { Cue = TEXT("E   Browse arrows"); }
    else if (Target.Offset.Size2D() < .4) { Cue = TEXT("N   Nearby fletcher"); }
    else if (FMath::Abs(Turn) > 5.) { Cue = FString::Printf(TEXT("Turn %s %.0f°"), Turn > 0. ? TEXT("right") : TEXT("left"), FMath::Abs(Turn)); }
    else { Cue = Target.InReach() ? TEXT("Aim at the green coat or use N") : TEXT("Move within 3 m"); }
    return FText::FromString(FString::Printf(TEXT("Fletcher    %.1f m\n%s"), Target.Offset.Size(), *Cue));
}

FText SAccountPanel::Motion() const
{
    if (!Mode.IsValid()) { return {}; }
    const auto& Game = Mode->Account();
    const auto* State = Game.Session().Visible();
    if (!State) { return {}; }
    const auto& Walk = Game.Walk();
    const auto& Step = Walk.Current();
    const auto At = FVector(State->Entities.FindChecked(State->Self).Pos) / 1000.;
    const TCHAR* Action = Step.bBlocked ? TEXT("Blocked") : Step.Speed == 70 ? TEXT("Running") :
        Step.Speed == 35 ? TEXT("Walking") : TEXT("Still");
    const FString Preview = State->Landing.IsEmpty() ? FString()
        : FString::Printf(TEXT("    +%d preview"), State->Landing.Num());
    return FText::FromString(FString::Printf(
        TEXT("%s    /    %.0f°\nLocal     %.2f,  %.2f m\nServer   %.2f,  %.2f m\nCorrections   %u      Portals   %u\nChunks   %d / %d%s"),
        Action, Step.Yaw * (360. / 4096.), Step.Feet.X, Step.Feet.Z, At.X, At.Z, Walk.Corrections(), Walk.Portals(),
        State->Chunks.Num(), State->Cells.Num() * 4, *Preview));
}


FString SAccountPanel::Feedback() const
{
    if (!Mode.IsValid()) { return {}; }
    const auto& Game = Mode->Account();
    if (bShopping && Offer.Vendor && !bSubmitted && Game.Notice().IsEmpty()) { return Game.PurchaseBlock(Offer); }
    return Game.Notice();
}

TSharedRef<SWidget> SAccountPanel::WorldNotice()
{
    return SNew(STextBlock).Font(Face(14)).ColorAndOpacity(BrassLight).AutoWrapText(true)
        .Text_Lambda([this] { return FText::FromString(Feedback()); })
        .Visibility_Lambda([this]
        {
            return Feedback().IsEmpty() ? EVisibility::Collapsed : EVisibility::Visible;
        });
}

void SAccountPanel::UpdateChat()
{
    const auto* State = World();
    if (!History || !State || State->Chat.IsEmpty() || Displayed == State->Chat.Last().Sequence) { return; }
    Displayed = State->Chat.Last().Sequence;
    History->ClearChildren();
    for (const auto& Line : State->Chat)
    {
        auto Row = SNew(SVerticalBox);
        Row->AddSlot().AutoHeight()[Label(ChannelName(Line), 12, Mint, true)];
        Row->AddSlot().AutoHeight().Padding(0, 3, 0, 12)
        [
            SNew(STextBlock).Font(Face(15)).AutoWrapText(true).WrappingPolicy(ETextWrappingPolicy::AllowPerCharacterWrapping)
                .Text(FText::FromString(Line.Text)).ColorAndOpacity(Parchment)
        ];
        History->AddSlot()[Row];
    }
    History->ScrollToEnd();
}

TSharedRef<SWidget> SAccountPanel::Conversation()
{
    auto Rows = SNew(SVerticalBox);
    Rows->AddSlot().AutoHeight()[Label(TEXT("SALTWIND    /    LOCAL CHAT"), 12, BrassLight, true)];
    Rows->AddSlot().AutoHeight().Padding(0, 6, 0, 14)
    [
        SNew(STextBlock).Font(Face(16, true)).ColorAndOpacity(Parchment).Text(this, &SAccountPanel::Company)
    ];
    Rows->AddSlot().AutoHeight()
    [
        SNew(SBox).HeightOverride(222)
        [
            SNew(SOverlay)
            + SOverlay::Slot().VAlign(VAlign_Center).HAlign(HAlign_Center)
            [
                SNew(STextBlock).Font(Face(14)).ColorAndOpacity(Haze).Text(FText::FromString(TEXT("No messages yet")))
                    .Visibility_Lambda([this] { return Displayed ? EVisibility::Collapsed : EVisibility::Visible; })
            ]
            + SOverlay::Slot()[SAssignNew(History, SScrollBox)]
        ]
    ];
    Rows->AddSlot().AutoHeight().Padding(0, 8, 0, 0)[WorldNotice()];
    Rows->AddSlot().AutoHeight().Padding(0, 14, 0, 10)
    [
        SNew(SBox).HeightOverride(52)
        [
            SAssignNew(Speech, SEditableTextBox)
            .Font(Face(16)).Padding(FMargin(12, 8))
            .HintText(FText::FromString(TEXT("Say something nearby…")))
            .ClearKeyboardFocusOnCommit(false)
            .OnTextCommitted_Lambda([this](const FText&, ETextCommit::Type How)
            {
                if (How == ETextCommit::OnEnter) { Act(EAction::Speak); }
            })
        ]
    ];
    Focus = Speech;
    Rows->AddSlot().AutoHeight()
    [
        SNew(SHorizontalBox)
        + SHorizontalBox::Slot().Padding(0, 0, 5, 0)[Button(TEXT("Say   /   Enter"), EAction::Speak, true)]
        + SHorizontalBox::Slot().Padding(5, 0, 0, 0)[Button(TEXT("Close   /   Esc"), EAction::Resume)]
    ];
    return MarketCard(Rows, FMargin(24));
}

TSharedRef<SWidget> SAccountPanel::Shop()
{
    auto Rows = SNew(SVerticalBox);
    Rows->AddSlot().AutoHeight()[Label(TEXT("SALTWIND    /    MARKET"), 12, Mint, true)];
    Rows->AddSlot().AutoHeight().Padding(0, 7, 0, 12)[Label(TEXT("Fletcher"), 26, Parchment, true)];
    Offer = World() ? World()->Fletcher() : FArrowOffer();
    if (Offer.Vendor)
    {
        auto Lot = SNew(SHorizontalBox);
        Lot->AddSlot()[Label(FString::Printf(TEXT("%u arrows"), Offer.Quantity), 18, Parchment, true)];
        Lot->AddSlot().AutoWidth()[Label(FString::Printf(TEXT("%u coins"), Offer.Price), 18, BrassLight, true)];
        Rows->AddSlot().AutoHeight().Padding(0, 7, 0, 12)
        [
            SNew(SBorder).BorderImage(FCoreStyle::Get().GetBrush(TEXT("WhiteBrush")))
                .BorderBackgroundColor(FLinearColor(.025f, .075f, .083f)).Padding(15)[Lot]
        ];
    }
    else { Rows->AddSlot().AutoHeight()[Label(TEXT("No local arrow listing"), 16, BrassLight)]; }
    Rows->AddSlot().AutoHeight().Padding(0, 8, 0, 0)
    [
        SNew(STextBlock).Font(Face(16, true)).ColorAndOpacity(Parchment).Text(this, &SAccountPanel::Details)
    ];
    Rows->AddSlot().AutoHeight().Padding(0, 5, 0, 12)
    [
        SNew(STextBlock).Font(Face(15)).ColorAndOpacity(Mint).Text(this, &SAccountPanel::Pack)
    ];
    Rows->AddSlot().AutoHeight()[WorldNotice()];
    if (Offer.Vendor)
    {
        // The last step and the starting inventory can arrive after N.
        // Re-evaluate the exact quote on screen without changing its terms.
        Rows->AddSlot().AutoHeight().Padding(0, 18, 0, 0)
        [
            SNew(SBox).IsEnabled_Lambda([this]
            {
                return !bSubmitted && World() && Mode->Account().PurchaseBlock(Offer).IsEmpty();
            })
            [Button(TEXT("Buy one lot"), EAction::Buy, true)]
        ];
    }
    Rows->AddSlot().AutoHeight().Padding(0, 10, 0, 0)[Button(TEXT("Close   /   Esc"), EAction::Resume)];
    if (Offer.Vendor && !Mode->Account().PurchaseBlock(Offer).IsEmpty()) { Focus = CloseShop; }
    return MarketCard(Rows, FMargin(24));
}

TSharedRef<SWidget> SAccountPanel::InWorld()
{
    auto Layers = SNew(SOverlay);
    if (bTalking || bShopping)
    {
        Layers->AddSlot().HAlign(HAlign_Left).VAlign(bTalking ? VAlign_Bottom : VAlign_Center).Padding(24)
        [
            SNew(SBox).WidthOverride(bTalking ? 484 : 405)[bTalking ? Conversation() : Shop()]
        ];
        return Layers;
    }
    auto Rows = SNew(SVerticalBox);
    Rows->AddSlot().AutoHeight()[Label(TEXT("SALTWIND    /    ONLINE"), 12, Mint, true)];
    Rows->AddSlot().AutoHeight().Padding(0, 5, 0, 0)
    [
        SNew(STextBlock).Font(Face(17, true)).ColorAndOpacity(Parchment).AutoWrapText(true).Text(this, &SAccountPanel::Details)
    ];
    if (!bWalking || bMotion)
    {
        Rows->AddSlot().AutoHeight().Padding(0, 4, 0, 0)
        [
            SNew(STextBlock).Font(Face(14)).ColorAndOpacity(Haze).Text(this, &SAccountPanel::Pack)
        ];
    }
    Rows->AddSlot().AutoHeight().Padding(0, 7, 0, 0)
    [
        SNew(STextBlock).Font(Face(14)).ColorAndOpacity(Mint).AutoWrapText(true).Text(this, &SAccountPanel::Company)
    ];
    Rows->AddSlot().AutoHeight().Padding(0, 4, 0, 0)[WorldNotice()];
    if (bWalking)
    {
        if (bTracking)
        {
            Rows->AddSlot().AutoHeight().Padding(0, 10, 0, 0)
            [
                SNew(STextBlock).Font(Face(14, true)).ColorAndOpacity(BrassLight).AutoWrapText(true).Text(this, &SAccountPanel::Direction)
            ];
        }
        if (bMotion)
        {
            Rows->AddSlot().AutoHeight().Padding(0, 12, 0, 0)
            [
                SNew(STextBlock).Font(Face(14)).ColorAndOpacity(Haze).Text(this, &SAccountPanel::Motion)
            ];
        }
    }
    else
    {
        Rows->AddSlot().AutoHeight().Padding(0, 16, 0, 0)[Button(TEXT("Resume"), EAction::Resume, true)];
        Rows->AddSlot().AutoHeight().Padding(0, 10, 0, 0)
        [
            SNew(SHorizontalBox)
            + SHorizontalBox::Slot().Padding(0, 0, 4, 0)[Button(TEXT("Characters"), EAction::Characters)]
            + SHorizontalBox::Slot().Padding(4, 0, 0, 0)[Button(TEXT("Sign out"), EAction::Cancel)]
        ];
    }
    Layers->AddSlot().HAlign(HAlign_Left).VAlign(VAlign_Top).Padding(24)
    [
        SNew(SBox).WidthOverride(bWalking ? 307 : 353)[MarketCard(Rows, FMargin(17), bWalking ? .81f : .96f)]
    ];
    if (bWalking)
    {
        Layers->SetVisibility(EVisibility::HitTestInvisible);
        Layers->AddSlot().HAlign(HAlign_Center).VAlign(VAlign_Center)
        [
            SNew(SBox).WidthOverride(6).HeightOverride(6)
            [
                SNew(SBorder).BorderImage(FCoreStyle::Get().GetBrush(TEXT("WhiteBrush")))
                    .BorderBackgroundColor(Parchment).Padding(0)
            ]
        ];
        auto Keys = SNew(SVerticalBox);
        Keys->AddSlot().AutoHeight()
        [
            SNew(STextBlock).Font(Face(15)).ColorAndOpacity(Mint)
                .Text_Lambda([this]
                {
                    if (!World() || World()->Chat.IsEmpty()) { return FText(); }
                    const auto& Last = World()->Chat.Last();
                    return FText::FromString(ChannelName(Last) + TEXT("    ") + Last.Text.Left(64));
                })
                .Clipping(EWidgetClipping::ClipToBounds).OverflowPolicy(ETextOverflowPolicy::Ellipsis)
                .Visibility_Lambda([this]
                {
                    return World() && !World()->Chat.IsEmpty() ? EVisibility::Visible : EVisibility::Collapsed;
                })
        ];
        Keys->AddSlot().AutoHeight().Padding(0, 3, 0, 0)
        [Label(TEXT("WASD   Move     Shift   Run     Tab   Pack     F3   Motion"), 13, Parchment)];
        Keys->AddSlot().AutoHeight().Padding(0, 3, 0, 0)
        [Label(TEXT("Enter   Chat     M   Track fletcher     N   Shop     E   Use"), 13, BrassLight)];
        Layers->AddSlot().HAlign(HAlign_Left).VAlign(VAlign_Bottom).Padding(24)
        [
            SNew(SBox).WidthOverride(484)[MarketCard(Keys, FMargin(15, 9), .86f)]
        ];
    }
    return Layers;
}
}
