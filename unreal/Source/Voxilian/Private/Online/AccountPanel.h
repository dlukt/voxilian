#pragma once

#include "OnlineClient.h"
#include "Widgets/SCompoundWidget.h"
#include "Styling/SlateTypes.h"

class AOnlineGameMode;
class SButton;
class SEditableTextBox;
class STextBlock;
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
    virtual FReply OnKeyDown(const FGeometry& Geometry, const FKeyEvent& Key) override;

private:
    enum class EAction : uint8
    {
        Login, Exit, Cancel, Slot0, Slot1, Refresh, Warden, Healer, Submit, Back, Resume, Characters
    };
    void Build(const FOnlineClient& Game);
    TSharedRef<SWidget> Sheet(const FOnlineClient& Game);
    TSharedRef<SWidget> InWorld(const FOnlineClient& Game);
    TSharedRef<SWidget> Button(FString Text, EAction Action, bool bAccent = false);
    FReply Act(EAction Action);
    float Scale() const;
    FText Details() const;
    FText Motion() const;
    FText Progress() const;

    TWeakObjectPtr<AOnlineGameMode> Mode;
    FEndpoints Endpoints;
    FSlateBrush Painting;
    FButtonStyle Primary, Secondary;
    TWeakPtr<SWidget> Focus;
    TSharedPtr<SEditableTextBox> NameBox;
    TSharedPtr<STextBlock> Notice;
    FString Status, Character;
    EScreen Page = EScreen::Home;
    int32 Slot = INDEX_NONE;
    uint32 Version = 0;
    bool bWalking = false, bMotion = false;
    bool bHealer = false;
    bool bDirty = true;
};
}
