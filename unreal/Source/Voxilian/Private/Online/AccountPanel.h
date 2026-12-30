#pragma once

#include "OnlineClient.h"
#include "Widgets/SCompoundWidget.h"
#include "Styling/SlateTypes.h"

class AOnlineGameMode;
class SButton;
class SEditableTextBox;
class STextBlock;
class SScrollBox;
class SVerticalBox;
class UTexture2D;

namespace Voxilian::Client
{
class SAccountPanel final : public SCompoundWidget
{
public:
    SLATE_BEGIN_ARGS(SAccountPanel) {}
    SLATE_END_ARGS()
    void Construct(const FArguments& Args, AOnlineGameMode* Owner, UTexture2D* Art);
    void Sync();
    virtual FReply OnPreviewKeyDown(const FGeometry& Geometry, const FKeyEvent& Key) override;
    virtual FReply OnKeyDown(const FGeometry& Geometry, const FKeyEvent& Key) override;

private:
    enum class EAction : uint8
    {
        Login, Exit, Cancel, Slot0, Slot1, Refresh, Warden, Healer, Submit, Back, Resume, Characters, Speak, Buy
    };
    void Build(const FOnlineClient& Game);
    TSharedRef<SWidget> Sheet(const FOnlineClient& Game);
    TSharedRef<SWidget> InWorld();
    TSharedRef<SWidget> Button(FString Text, EAction Action, bool bAccent = false);
    FReply Act(EAction Action);
    float Scale() const;
    const FWorldState* World() const;
    void UpdateChat();
    TSharedRef<SWidget> Conversation();
    TSharedRef<SWidget> Shop();
    FString Feedback() const;
    TSharedRef<SWidget> WorldNotice();
    FText Details() const;
    FText Company() const;
    FText Direction() const;
    FText Pack() const;
    FText Motion() const;
    FText Progress() const;

    TWeakObjectPtr<AOnlineGameMode> Mode;
    FEndpoints Endpoints;
    FSlateBrush Painting;
    FButtonStyle Primary, Secondary;
    TWeakPtr<SWidget> Focus, CloseShop;
    TSharedPtr<SEditableTextBox> NameBox;
    TSharedPtr<STextBlock> Notice;
    TSharedPtr<SEditableTextBox> Speech;
    TSharedPtr<SScrollBox> History;
    TOptional<uint32> Displayed;
    FArrowOffer Offer;
    FString Status, Character;
    EScreen Page = EScreen::Home;
    int32 Slot = INDEX_NONE;
    uint32 Version = 0;
    bool bWalking = false, bMotion = false, bTracking = false;
    bool bTalking = false, bShopping = false, bSubmitted = false;
    bool bHealer = false;
    bool bDirty = true;
};
}
