extends RefCounted

const Action := preload("res://world/actions.gd")
const Catalog := preload("res://world/catalog.gd")
const State := preload("res://world/state.gd")
const Inventory := preload("res://ui/adventurer.gd")
const UI := preload("res://ui/widgets.gd")
const Dialog := preload("res://ui/dialog.gd")

var game: Node
var menu: Dialog
var state: State:
    get: return game.state
var npc := 0
var viewing := false
var _amount: SpinBox
var _region := ""

func _init(owner: Node, dialog: Dialog) -> void:
    game = owner
    menu = dialog

func bank(handle: int) -> void:
    npc = handle
    viewing = false
    var data: Dictionary = Catalog.MOBS[state.entities[npc].proto]
    _region = data.get("vault", data.get("bank", ""))
    game.open("bank", "Bank & vault", _region + "    /    Private services")
    UI.note(menu.header, "%d coins in your pack" % state.count(2))
    if data.has("bank"):
        UI.label(menu.body, "ACCOUNT", &"Tag")
        var row := UI.row(menu.body)
        _amount = UI.number(row, 1, 65535, 1)
        _amount.name = "Amount"
        UI.grow(_amount)
        UI.button(row, "Deposit", _bank.bind("deposit"), "Deposit")
        UI.button(row, "Withdraw", _bank.bind("withdraw"), "Withdraw")
        UI.button(menu.body, "Check balance", _bank.bind("balance"), "Balance", true)
    if data.has("vault"):
        UI.line(menu.body)
        UI.label(menu.body, "REGIONAL VAULT", &"Tag")
        var fees := "Store for 1 coin per unit of bulk. Retrieval is free."
        if _region == "island":
            fees = "Store for 2 coins per unit of bulk. Retrieval costs 1 coin."
        UI.note(menu.body, fees + " Each region keeps its own vault.")
        UI.button(menu.body, "View vault", _vault.bind("list", 0), "Vault", true)

func _bank(verb: String) -> void:
    var command := "/bank %d %s" % [npc, verb]
    if verb != "balance":
        command += " %d" % int(_amount.value)
    game.send(Action.service(command))

func _vault(verb: String, id: int) -> void:
    if verb == "store" and not state.direct(id):
        return
    if verb == "retrieve" and (not state.inventory.has(id)
            or state.inventory[id].location != State.VAULT or state.inventory[id].container):
        return
    var command := "/vault %d %s" % [npc, verb]
    viewing = true
    if id:
        command += " %d" % id
    game.send(Action.service(command))

func refresh() -> void:
    if not state.entities.has(npc):
        game.close()
        return
    if not viewing:
        menu.header.get_child(-1).text = "%d coins in your pack" % state.count(2)
        return
    game.open("bank", "Regional vault", _region + "    /    Private services")
    UI.button(menu.footer, "Bank", bank.bind(npc))
    UI.button(menu.footer, "Refresh", _vault.bind("list", 0))
    UI.note(menu.header, "%d coins in your pack   ·   Store or retrieve whole stacks." % state.count(2))
    var island := _region == "island"
    var saved := state.tree(State.VAULT)
    UI.label(menu.body, "STORED HERE", &"Tag")
    if saved.is_empty():
        UI.note(menu.body, "Your vault is empty.")
    for id in saved:
        var it := state.inventory[id]
        var row := UI.row(menu.body)
        UI.label(row, "    ".repeat(state.depth(id)) + Inventory.item_text(it), &"", true)
        if not it.container:
            UI.button(row, "Retrieve  ·  1 coin" if island else "Retrieve",
                _vault.bind("retrieve", id), "Retrieve%d" % id, true)
    UI.line(menu.body)
    UI.label(menu.body, "CARRIED    /    STORAGE FEE INCLUDES CONTENTS", &"Tag")
    var fees := {}
    var pack := state.tree(State.DIRECT)
    for id in pack:
        var it := state.inventory[id]
        var cost: int = Catalog.ITEMS.get(it.proto, {}).get("bulk", 1) * it.qty * (2 if island else 1)
        var root := id
        while not state.direct(root):
            root = state.inventory[root].container
        fees[root] = fees.get(root, 0) + cost
    for id in pack:
        if not state.direct(id):
            continue
        var row := UI.row(menu.body)
        UI.label(row, Inventory.item_text(state.inventory[id]), &"", true)
        UI.button(row, "Store  ·  %d coins" % fees[id], _vault.bind("store", id), "Store%d" % id)

func trials(trainer: int, proto: int) -> void:
    var trials := []
    if proto in [2001, 2002]:
        trials = ["shalille", "qor"]
    elif proto == 2007:
        trials = ["scimitar"]
    if not trials:
        return
    var row := UI.row(menu.header)
    for name in trials:
        var command := "/trial %d %s" % [trainer, name]
        UI.button(row, name.capitalize() + " trial", game.send.bind(Action.service(command)),
            "Trial" + name.capitalize())
