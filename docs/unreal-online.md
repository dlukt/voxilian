# Enter Saltwind online

Use the Linux x86-64 Development game to create a character,
[walk through the market](#walk-through-saltwind),
[meet a Godot player](unreal-market.md) and switch characters on one
account. The figures are temporary and the server supplies the terrain.
The [local waystation](north-gate-review.md) appears as concept art on
the sign-in screen only.

![The Unreal sign-in screen showing the world address](media/online/login.webp)

## Start a session

1. Start a [disposable development world](../backend/voxilian/README.md#local-development).
   Follow its account setup **before the first start**. Create a test player
   with `offline_access` in the Voxilian realm. Use separate accounts for
   each player. Signing in twice on one account can interrupt the first session.
2. Run `bash tools/world_editor.sh online` from the repository root with
   UE 5.9 and Go 1.27 installed. For a standalone build, run
   `bash tools/world_editor.sh package` and open **Online.sh** in the
   printed Linux folder. Keep the whole folder together. **Voxilian.sh**
   still opens North Gate and **Saltwind.sh** plays the
   [offline recording](../testdata/replay/README.md#play-in-unreal).
3. Check the world address. Select **Sign in with browser** and sign in
   on the realm page. Linux needs a default browser and `xdg-open`.
   Return to the game when the browser prompts you. To stop while the
   browser is open, use **Cancel sign-in** or **Esc** in the game.
4. Choose an empty slot. Enter a name of 3–16 characters and choose a
   starter. Use **Create character** or press **Enter** in the name
   field. Choose **Enter as …** when the updated list arrives.
5. The market appears once the server confirms the full arrival. A new
   character starts with 500 coins. Open the menu with **Tab** or
   **Esc**. Select **Characters** to return to the list or **Sign out**
   to end the game session. On a shared computer,
   sign out separately in the browser.

Use the mouse or **Tab**, **Shift+Tab** and **Enter**. In the creation
screen, **Back** returns to the list without submitting. If a name is
taken, edit the name and try again. **Refresh list** checks the two slots
with the server.

| Starter | Skills | Spells |
| --- | --- | --- |
| Warden | Mace, Block, Dodge | Blink |
| Healer | Mace | Minor Heal, Bless, Blink |

Both spend 45 ability points. Blink is free. Both use the balanced
Godot attributes of 34 Might, 34 Intellect and 33 each for Stamina,
Agility, Mysticism and Aim. The server validates the name, slot, points
and abilities.

| Creating a Warden | Entering the market |
| --- | --- |
| ![Name and training selection](media/online/create.webp) | ![Fenn at the market with 500 coins](media/online/world.webp) |

## Walk through Saltwind

| Control | Action |
| --- | --- |
| **W A S D** | Walk forward, left, back and right. |
| **Shift** | Request a run. At less than 10 vigor the server switches to walking. |
| Mouse or arrow keys | Turn or look up and down, including while standing still. |
| **Enter** | Stop and open local chat. Type a line, then press **Enter** again to say it. |
| **M** | Show or hide the direction and distance to the fletcher. |
| **E** or **N** | Aim at the green coat and interact, or open the nearby fletcher directly. Within 3 m, select **Buy one lot** to request arrows. |
| **Tab** or **Esc** | Stop and check your pack. The rest of the world keeps moving. |
| **Resume** or **Esc** in a panel | Close the panel, capture the pointer and return to the game. |
| **F3** while walking | Show or hide position, heading and movement counters. |

Switching windows releases the pointer and stops movement. Return to
the game, select **Resume** and press the movement key again. A key held
in the menu cannot start a walk.

If the connection drops, the game clears the world. Sign in again and
select the character. The new connection starts with the server's saved
position and heading. The v1 character used here faced north on re-entry.

[Movement checks](unreal-movement.md) explain how to test the stop at
the arcade post, compare positions and distinguish an ordinary
correction from a portal transfer.

## Choose the development server

The defaults match the local Compose profile. To override them, set both
environment variables before launching the client. For example, with
the default ports, run

```sh
export VOXILIAN_ISSUER=http://127.0.0.1:8180/realms/voxilian
export VOXILIAN_WS_URL=ws://127.0.0.1:8080/ws
bash tools/world_editor.sh online
```

Use only trusted issuer and game addresses. Cleartext requires loopback
on both connections with explicit ports. Remote configurations require
`https://` for the issuer and `wss://` for the game, with the same paths
as above. The client does not import the Godot LAN profile. Never put
login information in an endpoint.

The [desktop helper](../auth/helper/) opens the external browser and
handles the PKCE exchange and loopback return. See
[RFC 8252](https://www.rfc-editor.org/rfc/rfc8252). Unreal requests a
memory-only login. The broker keeps the refresh token. Unreal receives
short-lived access tokens over a private channel for Hello and Reauth.
Sign-out closes the game connection immediately and asks the broker to
revoke its latest refresh token. If the issuer cannot confirm revocation,
the game reports a local sign-out. Use **Sign out** before exiting.

A second instance of the helper relays bounded binary WebSocket messages.
On the local profile, Unreal 5.9's Linux WebSocket implementation sent
the port in Host and omitted it in Origin. The gateway compares both.
Using the same Go library as the gateway keeps its origin checks intact.
Only the private channel adds a four-byte little-endian length. Each
[game packet](../testdata/protocol/README.md) remains one binary message.
The relay refuses redirects, text and messages outside 12–65,536 bytes.
Unreal owns the session, sequencing, acknowledgements and world state.

## Reproduce the account checks

`bash tools/world_editor.sh test` exercises the protocol vectors, a real
helper with no browser or network, a simulated account and failure cases,
and a separate game start on the empty Entry map. The tests interrupt
loading with renewal, handle a late update during a character switch and
check sign-out while a refresh is pending. They also feed nearby speech,
combat effects and death events through the live receive loop. An outage
test covers a temporarily unavailable access check, a rate limit and both
orders of renewal and roster requests. The last confirmed expiry remains
in force until the gateway accepts a new token. These automated tests
never open a player login.

For a live check, use a throwaway copy of the development realm.

- Cancel once and retry. Close the sign-in page once and cancel in the
  game. A missing browser must leave a retryable message.
- Create a Warden, return to **Characters**, try the same name again, then
  create a Healer in the second slot with another name. Enter both. Sign
  out and sign back in to verify the two saved names.
- With a 40-second access lifetime, stay online for over a minute.
  On the private development metrics endpoint check the counts for
  requests 101 and replies 201. The test recorded one Hello, three
  successful renewals, two arrivals and zero active sockets after sign-out.
- In a separate realm with a short maximum session lifetime, let the
  renewal expire. The game must remove the market, roster and inventory
  and invite a new sign-in. Check the client log for leaked credentials,
  authorization links or provider errors without sharing the log.

![The return to sign-in after the short-lived test expired](media/online/expired.webp)

The captures use loopback ports reserved for isolated tests. No account,
world snapshot or browser profile is included in the package.
