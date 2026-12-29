# Voxilian · Desktop player guide

Extract the entire ZIP into its own folder and keep all the files together.

**Windows 10 or 11, 64-bit** · Double-click **Voxilian.exe**. For an
older PC, try **Low graphics.cmd**. It requests
Direct3D 11 through ANGLE, a 960 × 540 window and a 30 FPS cap.
Keep `voxilian-auth.exe` next to the game. The playtest build is unsigned.

**Remote Desktop or AnyDesk** · Start **Remote desktop.cmd**. It uses
the same low graphics settings and keeps the pointer visible. **Hold
the right mouse button and drag** to look around. Release it to move
the pointer back to the middle, then drag again. Aim with the crosshair
and left-click to select. You can also look around with the arrow keys.

Press **F2** in the world to lock the pointer and look around without
holding a button. With **Remote desktop.cmd**, move to an edge of the
window to keep turning. Move back from the edge to stop. Press **F2**
again for right-drag. **Esc** releases the pointer for the menu.

**F1 → Controls** also lets you switch modes. The game remembers your
choice. The remote launcher always starts with right-drag enabled.

**Linux x86-64** · Start `Voxilian.x86_64` from your file manager or run
this in the extracted folder.

```sh
chmod +x Voxilian.x86_64 voxilian-auth
./Voxilian.x86_64
```

You need a keyboard and mouse and OpenGL 3.3 or Direct3D 11 on Windows.
The build includes the Godot 4.8 runtime. Press **F1** to change controls,
mouse sensitivity, interface size or volume. You can also reduce motion
and flashes or hide the weapon in your hand.

## Try it offline

**1** starts Practice island. Walk forward into the planks, step left to
pass them and turn with the mouse. **2** replays a recorded arrival in
Saltwind. Watch for a passing traveler and press **Tab** to see your pack.
You can explore the loaded area after the replay ends. Shops, combat and
saved characters require a live world.

Press **R** to restart either demo or **X** to interrupt the replay.
Press **Esc** to release the mouse. Click to resume or choose Main menu.

## Enter the live world

Choose **Play online** or press **3**. A LAN build shows the server
address on the sign-in screen. Keep the included `lan.json` in the
game folder. It holds the server address and public certificate. You
don't need to install a certificate or set up SSH. Use the separate
player login from the person running the world.

1. Select **Open browser**. Sign in on the realm's page, then return to
   the game. Your password stays in the browser. Enable **Remember me**
   only on your own computer. If the system keyring is unavailable, you
   can still play for this session.
2. Choose a free slot, name your character and select **Create character**.
   The starter attributes work as they are. Spend up to 45 points on
   abilities now or learn from trainers later. Blink is free.
3. Choose **Enter**. In town, use **M** to find the fletcher just northeast
   of your starting point. Select a destination to track it on the compass.
   Aim at the fletcher and press **E** when close. **N** also lists nearby
   people and items.
4. Buy one lot of arrows. With a fresh character you should now have 300
   coins, 20 arrows and an equipped mace. Open **Tab** to check. Press
   **Esc**, choose **Change character**, then enter again to check the save.

To play together, use different accounts. Signing in twice with the same
account can disconnect the first player. The world keeps running while you
use menus. Find a safe place before stepping away. **Esc → Sign out**
ends your game session and clears its remembered login. On shared machines
also sign out of the browser session.

## Default controls

| Key | Action |
|---|---|
| WASD, Shift, mouse | Walk, hold to run, look around |
| F2, right drag | Switch mouse modes, look around in remote mode |
| Arrow keys | Turn and look up or down in either mode |
| Left click, E | Select what you see, interact with your target or attack a creature |
| N, M | Nearby list, local map and field guide |
| Tab | Pack, equipment, food, bags and item details |
| B, C | Open abilities, use the ability you pinned |
| F, G | Attack (hold E or F to repeat against a creature), take a drop |
| V, K | Rest or stand, change safety for player combat |
| T | Trade with a nearby player, give an item or review an offer |
| Enter | Open chat history, choose Say, Yell, Emote or Group and send |
| Esc, F1 | Close the current panel or open the game menu, open settings |

## Targets and abilities

Left-click a player, creature or object to select it, or press **N** and
choose **Select**. Click empty space to clear the selection. **B** shows
the current target, learned abilities, mana costs and required reagents.
Weapon skills work passively. Use **Second Wind** below 25 vigor.

Choose **Pin** to put an ability next to your compass. **C** uses it on
what you're aiming at, falling back to your selection. To heal yourself
while looking at someone else, use **Self** in the book. Stand still
while casting. If a spell asks for a spoken choice, press **Enter**,
choose **Say** and answer before the prompt expires.

For a prism ritual, drop a three-sided prism and gather three casters
within 8 m. For Bond or Blood Inheritance, the owner chooses **Gear**.
Once the owner is channeling, the two helpers choose **Join**.

## Training a fighter

Characters start with **20 base HP**. Skills and spells each have their
own percentage. A tier tells you where an ability sits in its school.
Might increases melee damage, Aim helps you land hits and Agility helps
you evade them. Stamina helps with HP growth and recovery.

Open **B** to see which attack skills your equipment uses and how close
you are to improving them.

| Equipment | Attack skill | Proficiency |
|---|---|---|
| Empty hands | Punch | Brawling |
| Starter mace | Slash | Mace |
| Bow or crossbow | Fire | Archery |

Use **Tab → Mace → Details → Unequip** to fight bare-handed. Punch costs
10 starting points, Brawling 25 and Dodge 25. With a budget of 45,
pick Punch and Brawling for offense, or Punch and Dodge for defense.
The Armsmaster west of the town center offers more skills. If a lesson
needs more training, the tutor shows how your best three skills in the
preceding tier compare with the requirement.

**From swing 75 onward, every eligible hit gives you a chance to improve.**
Misses build practice too. For example, if you miss on swing 75, hit on
76 and get no gain, a hit on 77 gives you another chance. Attacks rejected
for range or timing do not count.

At **75 / 75** the book shows **Ready**. You can rest, fight a different
rat or sign out and keep your progress. A check picks your attack skill
or proficiency. If you know it, it can improve by one percentage point.
A gain resets practice to zero. Your first swing with a different
proficiency starts a new count at one.

Press **Enter** to review when you became ready and which skills improved.
Gains also appear above the crosshair. Dodge can improve after a kill if
you evaded an attack.

## Your first hunt and how to rest

Follow the east road out of Saltwind. Aim at the first Young Rat near
the gate or select it with **N**. Get within 2 m and **hold E or F**
to swing about once a second. Release to stop. Tap for a single swing.

The attack stays on that rat even if you look away. If it moves out
of reach, swings pause until it's back in range. Changing your selection,
opening a menu or chat, or switching windows ends the attack. When the rat
dies, aim at a drop and press **G**. Holding a key never selects another
creature, collects loot or repeats an attack against a player.

If you need to retreat, head west through the gate. The town is
protected. The world keeps moving while your pack is open.

Punching costs vigor. The rat attacks on its own once a second while
in reach, even if you stop punching. **Young Rat was hit** means the
rat took damage. **You were hit** shows your remaining HP. Press
**Enter** to review both sides of the fight.

Press **V** to rest, or open **Tab → Rest**. Look for **Resting** below
your bars. Press **V** again to stand. Rest restores **vigor** up to
the limit shown under the bar. For example, if the limit is 80 and you
already have 100/200, resting won't add more. HP recovers separately
over time. Second Wind temporarily pauses vigor recovery from rest.

For faster recovery, open **M** and track **Shrine**. Follow the compass
to the plus sign under the copper roof. Resting there gives three times
the usual vigor per tick. The limit stays the same.

## Trade, travel and recovery

Other players have temporary labels such as **Blue traveler**. These
refer to the coat you see and can change on your next visit. Confirm the
recipient before giving an item. Gifts start disabled. In **Trade** the
recipient can enable them. Changing a trade clears both confirmations.
Review the new terms before accepting.

Use a banker's menu to store coins or open the regional vault. Storage
costs depend on bulk and location. A bag includes its contents. Press
**Enter** to read the full text of a long private reply.

Outside town, a **+** above a fallen creature marks loot. Aim at it and
press **G**, or press **N** to see all the items. If you wake up
in the Underworld, take the north gate home. The map shows a snapshot of
the area when you open it. Reopen it after traveling.

## Connection help

The LAN build uses one TCP port on the server for both sign-in and
play. The browser opens on the **same computer as the game**. Seeing
`127.0.0.1:8180` there is expected. The sign-in helper uses that local
port while you play. Close any other running copy before starting.

Without a LAN profile, the game connects to the local development server.
The local defaults are `ws://127.0.0.1:8080/ws` and
`http://127.0.0.1:8180/realms/voxilian`. A hosted session uses both
`VOXILIAN_WS_URL` (a `wss://` address ending in `/ws`) and
`VOXILIAN_ISSUER` (an `https://` address ending in `/realms/voxilian`).
Use only addresses supplied by a trusted server operator.

After a disconnect, sign in again and check your pack before repeating a
purchase or trade. If the browser fails to open, check your desktop's
default browser. On Linux, also check the `xdg-open` command from
`xdg-utils` and the executable permission on `voxilian-auth`.

When reporting a problem, include the build, OS version, location,
steps and the visible error. Leave out passwords, browser addresses,
tokens, private messages and account information.
