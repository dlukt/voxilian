# Meet at the Saltwind fletcher

Join the same classic development world with one [Godot client](client-guide.md)
and one [Unreal client](unreal-online.md). Use two separate test accounts
and a fresh character for each buyer. Both characters start with a mace
in hand and 500 coins. This is the [first two-player route](client-roadmap.md#the-first-online-playtest).

| From Godot | From Unreal |
| --- | --- |
| ![One blue traveler facing the Godot player across the square](media/online/market-godot.webp) | ![The same meeting from the Unreal side](media/online/market-unreal.webp) |

## Find each other

1. Step back from the shared spawn and turn to face the other player.
   Take turns walking across the plaza and back. Each player should see
   a single traveler move. The Unreal panel shows the nearest traveler
   and the distance in metres. Look for a colored cloak among the
   temporary figures.
2. Stop and press **Enter**. Say a line and wait for an answer. Open chat
   again to compare the two messages. Press **Esc** to close it. Check
   the position on **F3** in Unreal before and after typing.
3. Press **Tab** to check both packs. Leave the other player's pack open.
   The buyer should close theirs and approach the fletcher at X = 2,
   Z = −2, northeast of the spawn.

The server gives each client its own handles. Only the local player's
character name comes from the roster. Both clients assign colors in
arrival order. In these two-player runs both saw **Blue traveler**.
The label can change when someone returns. It cannot identify an
account across sessions.

| Local chat in Godot | Local chat in Unreal |
| --- | --- |
| ![Two delivered lines in Godot](media/online/chat-godot.webp) | ![The same two lines with the speakers reversed](media/online/chat-unreal.webp) |

## Buy one lot

- **In Unreal**, press **M** to track the fletcher. Approach within 3 m
  of the figure in the green coat. Aim and press **E** or use **N** to
  check the offer directly. Choose **Buy one lot**. Wait for the
  confirmation and press **Esc**.
- **In Godot**, press **M** to pick the fletcher on the map. Aim and
  press **E** or press **N** and choose **Interact** beside **Fletcher**.
  Leave the quantity at one and buy **Arrow**.
- Check **Tab** on both sides. Sign out just the buyer. Watch for that
  traveler to disappear, then sign back in and enter the same character.
  Reopen both packs and move. The other player should see one returning
  traveler and a single moving figure. Repeat with the buyer on the
  other client.

[The fletcher](../backend/voxilian/seed/vendors.yaml) is vendor prototype
2022. The current lot for listing 2201 contains 20 arrows and costs
200 coins. Unreal displays the quantity and price from the live shop
list. It sends the current vendor handle, listing and **one lot**. Go
checks reach, sight, price and inventory. The pack changes only on
inventory messages from the server. An unconfirmed purchase is never
resubmitted automatically.

An error in v1 has no request ID. A late speech or movement error can
arrive between ordering and receiving the arrows. Unreal keeps the
order locked until the pack shows both the payment and the delivery.
If the outcome is unclear or no receipt arrives within 15 seconds,
choose **Tab → Characters** and enter with the same character. Check
the freshly loaded pack before deciding whether to order again.
Closing and reopening the shop alone keeps the lock.

## Linux rehearsal

The development builds ran on one Linux x86-64 machine in separate
windows with disposable accounts. The Godot 4.8 and Go sources came
from `09c7ab7`. The Unreal Engine 5.9 game used `45953b0`. Both games
started outside the editor with the checkout hidden. The temporary
server used v1 classic terrain. No account data is part of the build.

| Buyer | Buyer's pack after signing back in | Other player's pack |
| --- | --- | --- |
| Cedric in Unreal | 300 coins, 20 arrows | Maren in Godot kept 500 coins and no arrows |
| Linn in Godot | 300 coins, 20 arrows | Sorin in Unreal kept 500 coins and no arrows |

| Unreal buys | Godot buys |
| --- | --- |
| ![The Unreal buyer with a confirmed purchase and equipped mace](media/online/receipt-unreal.webp) | ![Godot's pack after returning with the arrows](media/online/receipt-godot.webp) |

For each run, read the private development metrics before and after.
Two Say requests (117) produced four Said deliveries (209). Each
connection received both messages. The movement counter (102) did
not advance while typing. The double click in Unreal and the single
click in Godot each produced one Buy (114) in their respective runs.
There were three world arrivals (219), no errors (202) and no active
sockets after both players signed out.

Read-only checks of the disposable save before purchase, after delivery,
after re-entry and after both sign-outs matched the displays. All four
maces stayed equipped with 200 durability. The other player's item IDs,
quantities, slots and durability were unchanged. The returning buyer
appeared once as **Teal traveler** on the uninterrupted connection.

The Unreal market currently exposes local speech, the fletcher's arrow
lot and a summary of the pack. Other vendors, chat channels and full
equipment controls remain in the [character milestone](unreal-implementation-plan.md#u10-play-a-complete-character).
The [west gate journey](unreal-west-gate.md) includes the return trip
and a repeat of both purchases on procedural terrain.

## Regression tests

Run `bash tools/world_editor.sh test`. The `Voxilian.Runtime.Online.Market`
tests cover arrivals and departures, chat history and UTF-8 limits,
the 3 m boundary, changed offers, missing receipts, delayed errors
before and during split inventory updates, safe exit to the roster
and a rejection arriving while the access token renews. These tests
run offline. Repeat the two-client visit for the live checks above.
