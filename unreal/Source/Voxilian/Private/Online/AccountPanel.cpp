#include "AccountPanel.h"

#include "OnlineGame.h"
#include "Brushes/SlateColorBrush.h"
#include "Engine/GameViewportClient.h"
#include "Engine/Texture2D.h"
#include "Engine/UserInterfaceSettings.h"
#include "Engine/World.h"
#include "Framework/Application/SlateApplication.h"
#include "Kismet/KismetSystemLibrary.h"
#include "Rendering/DrawElements.h"
#include "Styling/CoreStyle.h"
#include "Widgets/Images/SImage.h"
#include "Widgets/Input/SButton.h"
#include "Widgets/Input/SEditableTextBox.h"
#include "Widgets/Layout/SBorder.h"
#include "Widgets/Layout/SBox.h"
#include "Widgets/Layout/SDPIScaler.h"
#include "Widgets/Layout/SScaleBox.h"
#include "Widgets/SBoxPanel.h"
#include "Widgets/SLeafWidget.h"
#include "Widgets/SOverlay.h"
#include "Widgets/Text/STextBlock.h"

namespace Voxilian::Client
{
namespace
{
const FLinearColor Night(.005f, .016f, .023f);
const FLinearColor Parchment(.98f, .94f, .83f);
const FLinearColor BrassLight(.96f, .66f, .29f);
const FLinearColor Mint(.44f, .84f, .75f);
const FLinearColor Haze(.65f, .76f, .77f);

FSlateFontInfo Face(int32 Size, bool bBold = false)
{
    return FCoreStyle::GetDefaultFontStyle(bBold ? TEXT("Bold") : TEXT("Regular"), Size);
}

TSharedRef<STextBlock> Label(const FString& Text, int32 Size, FLinearColor Color, bool bBold = false)
{
    return SNew(STextBlock).Font(Face(Size, bBold)).Text(FText::FromString(Text)).ColorAndOpacity(Color);
}

FButtonStyle ButtonColors(FLinearColor Normal, FLinearColor Hover, FLinearColor Down)
{
    return FButtonStyle().SetNormal(FSlateColorBrush(Normal)).SetHovered(FSlateColorBrush(Hover))
        .SetPressed(FSlateColorBrush(Down)).SetNormalPadding(FMargin(0)).SetPressedPadding(FMargin(0, 1, 0, 0));
}

class SSeaShade final : public SLeafWidget
{
public:
    SLATE_BEGIN_ARGS(SSeaShade) {}
    SLATE_END_ARGS()
    void Construct(const FArguments&) {}
    virtual FVector2D ComputeDesiredSize(float) const override { return FVector2D::ZeroVector; }
    virtual int32 OnPaint(const FPaintArgs&, const FGeometry& Geo, const FSlateRect&,
        FSlateWindowElementList& List, int32 Layer, const FWidgetStyle&, bool) const override
    {
        const float W = Geo.GetLocalSize().X;
        const float Tail = FMath::Min(1.f, 890.f / FMath::Max(W, 1.f));
        TArray<FSlateGradientStop> Stops;
        Stops.Emplace(FVector2f(0, 0), Night.CopyWithNewOpacity(.98f));
        Stops.Emplace(FVector2f(W * .52f * Tail, 0), Night.CopyWithNewOpacity(.88f));
        Stops.Emplace(FVector2f(W * Tail, 0), Night.CopyWithNewOpacity(W < 820 ? .68f : .03f));
        FSlateDrawElement::MakeGradient(List, Layer, Geo.ToPaintGeometry(), MoveTemp(Stops), Orient_Vertical);
        return Layer;
    }
};

// The waystation's eight-point sun mark, drawn at the widget scale.
class SSunMark final : public SLeafWidget
{
public:
    SLATE_BEGIN_ARGS(SSunMark) {}
    SLATE_END_ARGS()
    void Construct(const FArguments&) {}
    virtual FVector2D ComputeDesiredSize(float) const override { return {50, 50}; }
    virtual int32 OnPaint(const FPaintArgs&, const FGeometry& Geo, const FSlateRect&,
        FSlateWindowElementList& List, int32 Layer, const FWidgetStyle&, bool) const override
    {
        const FVector2f Center(25, 25);
        auto Stroke = [&](TArray<FVector2f> Points)
        {
            FSlateDrawElement::MakeLines(List, Layer, Geo.ToPaintGeometry(), MoveTemp(Points),
                ESlateDrawEffect::None, BrassLight, true, 1.5f);
        };
        TArray<FVector2f> Ring;
        for (int32 I = 0; I <= 32; ++I)
        {
            const float Angle = UE_PI * I / 16.f;
            const FVector2f D(FMath::Cos(Angle), FMath::Sin(Angle));
            Ring.Add(Center + D * 13);
            if (!(I % 4) && I < 32)
            {
                const FVector2f Side(-D.Y * 2.8f, D.X * 2.8f);
                Stroke({Center + 5 * D - Side, Center + (I % 8 ? 18 : 24) * D, Center + 5 * D + Side});
            }
        }
        Stroke(MoveTemp(Ring));
        return Layer;
    }
};
}

void SAccountPanel::Construct(const FArguments&, AOnlineGameMode* Owner, UTexture2D* Art)
{
    Mode = Owner;
    Endpoints = FEndpoints::FromEnvironment();
    if (Art)
    {
        Painting.SetResourceObject(Art);
        Painting.SetImageSize(FVector2f(Art->GetSizeX(), Art->GetSizeY()));
        Painting.DrawAs = ESlateBrushDrawType::Image;
    }
    Primary = ButtonColors(BrassLight, Parchment, FLinearColor(.72f, .4f, .16f));
    Secondary = ButtonColors(FLinearColor(.026f, .074f, .083f), FLinearColor(.06f, .16f, .17f),
        FLinearColor(.012f, .04f, .045f));
}

float SAccountPanel::Scale() const
{
    FVector2D Size(1280, 720);
    if (Mode.IsValid() && Mode->GetWorld()->GetGameViewport()) { Mode->GetWorld()->GetGameViewport()->GetViewportSize(Size); }
    // The viewport overlay already applies the project's DPI curve.
    // Fit one sheet to the shorter axis without scaling it twice at 720p.
    const float ViewScale = GetDefault<UUserInterfaceSettings>()->GetDPIScaleBasedOnSize(
        FIntPoint(FMath::RoundToInt(Size.X), FMath::RoundToInt(Size.Y)));
    const double Width = Size.X < Size.Y ? Size.X / 630. : FMath::Max(1., Size.X / 1350.);
    const float Wanted = FMath::Clamp(FMath::Min3(Size.Y / 750., Size.X / 540., Width), .45, 3.);
    return Wanted / FMath::Max(.01f, ViewScale);
}

TSharedRef<SWidget> SAccountPanel::Button(FString Text, EAction Action, bool bAccent)
{
    TSharedPtr<SButton> Control;
    auto Row = SNew(SBox).HeightOverride(52)
    [
        SAssignNew(Control, SButton)
        .ButtonStyle(bAccent ? &Primary : &Secondary)
        .HAlign(HAlign_Center).VAlign(VAlign_Center)
        .ContentPadding(FMargin(14, 0)).OnClicked(this, &SAccountPanel::Act, Action)
        [
            SNew(SScaleBox).Stretch(EStretch::ScaleToFit).StretchDirection(EStretchDirection::DownOnly)
            [ Label(Text, 15, bAccent ? Night : Parchment, true) ]
        ]
    ];
    if (!Focus.IsValid()) { Focus = Control; }
    return Row;
}

void SAccountPanel::Sync()
{
    const auto& Game = Mode->Account();
    const auto* PC = Mode->Controls();
    const bool bControl = PC && PC->Walking();
    const bool bReport = PC && PC->ShowingMotion();
    bDirty |= bWalking != bControl || bMotion != bReport;
    bWalking = bControl;
    bMotion = bReport;
    const bool bNewList = Version != Game.RosterVersion();
    if (!bDirty && !bNewList && Page == Game.Screen())
    {
        if (Status == Game.Notice()) { return; }
        if (NameBox)
        {
            // Keep the text box and caret alive while editing a rejected name.
            Status = Game.Notice();
            Notice->SetText(FText::FromString(Status));
            Notice->SetVisibility(Status.IsEmpty() ? EVisibility::Collapsed : EVisibility::Visible);
            return;
        }
    }
    Version = Game.RosterVersion();
    Page = Game.Screen();
    Status = Game.Notice();
    if (Page == EScreen::Home || bNewList)
    {
        Slot = INDEX_NONE;
        Character.Reset();
        bHealer = false;
    }
    Build(Game);
    bDirty = false;
    if (auto Target = Focus.Pin()) { FSlateApplication::Get().SetKeyboardFocus(Target, EFocusCause::Navigation); }
}

void SAccountPanel::Build(const FOnlineClient& Game)
{
    Focus.Reset();
    NameBox.Reset();
    Notice.Reset();
    auto Layers = SNew(SOverlay);
    if (Page == EScreen::Playing)
    {
        Layers->AddSlot()[InWorld(Game)];
    }
    else
    {
        if (Painting.GetResourceObject())
        {
            Layers->AddSlot()
            [
                SNew(SScaleBox).Stretch(EStretch::ScaleToFill).Clipping(EWidgetClipping::ClipToBounds)
                [ SNew(SImage).Image(&Painting) ]
            ];
        }
        Layers->AddSlot()[SNew(SSeaShade)];
        Layers->AddSlot().HAlign(HAlign_Left).VAlign(VAlign_Center).Padding(60, 12, 24, 12)
        [
            SNew(SBox).WidthOverride(404)[Sheet(Game)]
        ];
    }
    ChildSlot[SNew(SDPIScaler).DPIScale(this, &SAccountPanel::Scale)[Layers]];
}

TSharedRef<SWidget> SAccountPanel::Sheet(const FOnlineClient& Game)
{
    auto Rows = SNew(SVerticalBox);
    auto Add = [&](TSharedRef<SWidget> Widget, float Above = 12)
    {
        Rows->AddSlot().AutoHeight().Padding(0, Above, 0, 0)[Widget];
    };
    auto Pair = [&](TSharedRef<SWidget> Left, TSharedRef<SWidget> Right)
    {
        Add(SNew(SHorizontalBox)
            + SHorizontalBox::Slot().Padding(0, 0, 5, 0)[Left]
            + SHorizontalBox::Slot().Padding(5, 0, 0, 0)[Right]);
    };
    Add(SNew(SHorizontalBox)
        + SHorizontalBox::Slot().AutoWidth()[SNew(SSunMark)]
        + SHorizontalBox::Slot().Padding(14, 0, 0, 0).VAlign(VAlign_Center)
        [ Label(TEXT("V O X I L I A N"), 15, Parchment, true) ], 0);
    const bool bNew = Page == EScreen::Roster && Slot != INDEX_NONE;
    const FString Title = bNew ? TEXT("New character") : Page == EScreen::Roster ? TEXT("Characters") : TEXT("Saltwind");
    Add(Label(Title, Title.Len() > 10 ? 32 : 46, Parchment, true), 29);
    if (Page == EScreen::Home)
    {
        FString Host = Endpoints.Server;
        Host.RemoveFromEnd(TEXT("/ws"));
        Host.RemoveFromStart(TEXT("wss://"));
        Host.RemoveFromStart(TEXT("ws://"));
        const FString Location = Endpoints.Issuer.StartsWith(TEXT("http://")) ? TEXT("Local world") : TEXT("Online world");
        Add(SNew(STextBlock).Font(Face(15)).AutoWrapText(true).ColorAndOpacity(Mint)
            .Text(FText::FromString(Endpoints.Valid() ? Location + TEXT("   /   ") + Host : TEXT("Invalid server configuration"))), 4);
    }
    if (bNew || !Status.IsEmpty())
    {
        Add(SAssignNew(Notice, STextBlock).Visibility(Status.IsEmpty() ? EVisibility::Collapsed : EVisibility::Visible)
            .Font(Face(15)).ColorAndOpacity(Page == EScreen::Roster ? BrassLight : Parchment)
            .AutoWrapText(true).Text(FText::FromString(Status)), 16);
    }
    if (Page == EScreen::Home)
    {
        Add(Button(TEXT("Sign in with browser"), EAction::Login, true), 38);
        Add(Button(TEXT("Quit game"), EAction::Exit));
        Add(Label(TEXT("Choose a character after signing in."), 14, Haze), 24);
    }
    else if (bNew)
    {
        Add(Label(TEXT("Name    /    3–16 characters"), 14, Haze), 20);
        Add(SNew(SBox).HeightOverride(52)
        [
            SAssignNew(NameBox, SEditableTextBox)
            .Font(Face(17)).Padding(FMargin(12, 8))
            .Text(FText::FromString(Character)).SelectAllTextWhenFocused(false).ClearKeyboardFocusOnCommit(false)
            .OnTextChanged_Lambda([this](const FText& Value)
            {
                if (!Character.Equals(Value.ToString(), ESearchCase::CaseSensitive) && Mode.IsValid())
                {
                    Mode->Account().EditName();
                }
                Character = Value.ToString();
            })
            .OnTextCommitted_Lambda([this](const FText&, ETextCommit::Type How)
            {
                if (How == ETextCommit::OnEnter) { Act(EAction::Submit); }
            })
        ]);
        Focus = NameBox;
        Add(Label(TEXT("Starting abilities"), 14, Haze), 20);
        Pair(Button(TEXT("Warden"), EAction::Warden, !bHealer), Button(TEXT("Healer"), EAction::Healer, bHealer));
        Add(Label(bHealer ? TEXT("Mace, Minor Heal, Bless and Blink") : TEXT("Mace, Block, Dodge and Blink"), 14, Mint));
        Add(Label(TEXT("Balanced attributes   /   200 points"), 14, Haze), 6);
        Add(Button(TEXT("Create character"), EAction::Submit, true), 24);
        Add(Button(TEXT("Back"), EAction::Back));
    }
    else if (Page == EScreen::Roster)
    {
        for (int32 I = 0; I < 2; ++I)
        {
            const auto* Row = Game.Session().Roster().FindByPredicate([I](const auto& Entry) { return Entry.Slot == I; });
            const FString TitleText = Row ? FString::Printf(TEXT("Enter as %s"), *Row->Name)
                : FString::Printf(TEXT("Create character   /   Slot %d"), I + 1);
            Add(Button(TitleText, I ? EAction::Slot1 : EAction::Slot0, Row != nullptr), I ? 12 : 26);
        }
        Pair(Button(TEXT("Refresh list"), EAction::Refresh), Button(TEXT("Sign out"), EAction::Cancel));
    }
    else if (Page != EScreen::SigningOut)
    {
        if (Page == EScreen::Joining)
        {
            Add(SNew(STextBlock).Font(Face(14)).ColorAndOpacity(Mint).Text(this, &SAccountPanel::Progress));
        }
        Add(Button(Page == EScreen::Browser ? TEXT("Cancel sign-in") : TEXT("Sign out"), EAction::Cancel), 30);
    }
    return Rows;
}

FText SAccountPanel::Progress() const
{
    if (!Mode.IsValid()) { return {}; }
    const auto& Session = Mode->Account().Session();
    return FText::FromString(FString::Printf(TEXT("%d cells    /    %d chunks"),
        Session.StagedCells(), Session.StagedChunks()));
}

FText SAccountPanel::Details() const
{
    const auto* State = Mode.IsValid() ? Mode->Account().Session().Visible() : nullptr;
    if (!State) { return {}; }
    int32 Coins = 0;
    for (const auto& Pair : State->Inventory)
    {
        const auto& Item = Pair.Value;
        if (Item.Proto == 2 && Item.Location == 0 && Item.Slot == TEXT("pack")) { Coins += Item.Qty; }
    }
    return FText::FromString(FString::Printf(TEXT("%s    /    %d coins"), *State->Name, Coins));
}

FText SAccountPanel::Motion() const
{
    if (!Mode.IsValid()) { return {}; }
    const auto& Game = Mode->Account();
    const auto* World = Game.Session().Visible();
    if (!World) { return {}; }
    const auto& Walk = Game.Walk();
    const auto& Step = Walk.Current();
    const auto At = FVector(World->Entities.FindChecked(World->Self).Pos) / 1000.;
    const TCHAR* Action = Step.bBlocked ? TEXT("Blocked") : Step.Speed == 70 ? TEXT("Running") :
        Step.Speed == 35 ? TEXT("Walking") : TEXT("Still");
    return FText::FromString(FString::Printf(
        TEXT("%s    /    %.0f°\nLocal     %.2f,  %.2f m\nServer   %.2f,  %.2f m\nCorrections   %u      Portals   %u"),
        Action, Step.Yaw * (360. / 4096.), Step.Feet.X, Step.Feet.Z, At.X, At.Z, Walk.Corrections(), Walk.Portals()));
}

TSharedRef<SWidget> SAccountPanel::InWorld(const FOnlineClient& Game)
{
    auto Rows = SNew(SVerticalBox);
    Rows->AddSlot().AutoHeight()[Label(TEXT("SALTWIND    /    ONLINE"), 12, Mint, true)];
    Rows->AddSlot().AutoHeight().Padding(0, 5, 0, 0)
    [
        SNew(STextBlock).Font(Face(17, true)).ColorAndOpacity(Parchment).AutoWrapText(true).Text(this, &SAccountPanel::Details)
    ];
    if (!Game.Notice().IsEmpty())
    {
        Rows->AddSlot().AutoHeight().Padding(0, 8, 0, 0)
        [
            SNew(STextBlock).Font(Face(14)).ColorAndOpacity(BrassLight).AutoWrapText(true)
            .Text(FText::FromString(Game.Notice()))
        ];
    }
    if (bWalking)
    {
        if (bMotion)
        {
            Rows->AddSlot().AutoHeight().Padding(0, 12, 0, 0)
            [
                SNew(STextBlock).Font(Face(14)).ColorAndOpacity(BrassLight).Text(this, &SAccountPanel::Motion)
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
    const auto* White = FCoreStyle::Get().GetBrush(TEXT("WhiteBrush"));
    auto Layers = SNew(SOverlay);
    Layers->AddSlot().HAlign(HAlign_Left).VAlign(VAlign_Top).Padding(25)
    [
        SNew(SBox).WidthOverride(bWalking ? 307 : 353)
        [
            SNew(SBorder).BorderImage(White)
            .BorderBackgroundColor(Night.CopyWithNewOpacity(bWalking ? .81f : .96f)).Padding(17)[Rows]
        ]
    ];
    if (bWalking)
    {
        Layers->SetVisibility(EVisibility::HitTestInvisible);
        Layers->AddSlot().HAlign(HAlign_Center).VAlign(VAlign_Center)
        [
            SNew(SBox).WidthOverride(6).HeightOverride(6)
            [ SNew(SBorder).BorderImage(White).BorderBackgroundColor(Parchment).Padding(0) ]
        ];
        Layers->AddSlot().HAlign(HAlign_Left).VAlign(VAlign_Bottom).Padding(25)
        [
            SNew(SBorder).BorderImage(White).BorderBackgroundColor(Night.CopyWithNewOpacity(.83f)).Padding(15, 9)
            [ Label(TEXT("WASD   Move     Shift   Run     Tab   Menu     F3   Motion"), 13, Parchment) ]
        ];
    }
    return Layers;
}

FReply SAccountPanel::Act(EAction Action)
{
    if (!Mode.IsValid() || Mode->Account().Screen() != Page) { return FReply::Handled(); }
    auto& Game = Mode->Account();
    switch (Action)
    {
    case EAction::Login:
        Game.SignIn(Endpoints, FPlatformTime::Seconds());
        break;
    case EAction::Exit:
        UKismetSystemLibrary::QuitGame(Mode.Get(), Mode->GetWorld()->GetFirstPlayerController(), EQuitPreference::Quit, false);
        break;
    case EAction::Cancel:
        Game.SignOut();
        break;
    case EAction::Refresh:
        Game.RefreshRoster();
        break;
    case EAction::Slot0:
    case EAction::Slot1:
    {
        const uint8 Index = Action == EAction::Slot1;
        if (Game.Session().Roster().ContainsByPredicate([Index](const auto& Entry) { return Entry.Slot == Index; }))
        {
            Game.Enter(Index);
        }
        else
        {
            Game.EditName();
            Slot = Index;
            Character.Reset();
            bHealer = false;
            bDirty = true;
        }
        break;
    }
    case EAction::Warden:
    case EAction::Healer:
        bHealer = Action == EAction::Healer;
        bDirty = true;
        break;
    case EAction::Back:
        Game.EditName();
        Slot = INDEX_NONE;
        bDirty = true;
        break;
    case EAction::Submit:
    {
        if (Slot == INDEX_NONE) { break; }
        Wire::FCharacterCreate New{uint8(Slot), Character, 0, 0, 0, 0, {}, {34, 34, 33, 33, 33, 33}, {}, {452}};
        if (bHealer) { New.Spells = {2, 11}; }
        else { New.Skills.Append({401, 404}); }
        Game.Create(New);
        break;
    }
    case EAction::Resume:
        Mode->Resume();
        break;
    case EAction::Characters:
        Game.Leave();
        break;
    }
    return FReply::Handled();
}

FReply SAccountPanel::OnKeyDown(const FGeometry& Geometry, const FKeyEvent& Key)
{
    if (Key.GetKey() == EKeys::Escape || Key.GetKey() == EKeys::Gamepad_FaceButton_Right)
    {
        if (Page == EScreen::Roster && Slot != INDEX_NONE) { return Act(EAction::Back); }
        if (Page == EScreen::Playing && !bWalking) { return Act(EAction::Resume); }
        if (Page == EScreen::Browser) { return Act(EAction::Cancel); }
    }
    return SCompoundWidget::OnKeyDown(Geometry, Key);
}
}
