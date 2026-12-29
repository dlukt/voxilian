extends RefCounted

const State := preload("res://world/state.gd")
const UI := preload("res://ui/widgets.gd")
const Action := preload("res://world/actions.gd")
const Inventory := preload("res://ui/adventurer.gd")
const Dialog := preload("res://ui/dialog.gd")
const Catalog := preload("res://world/catalog.gd")

var game: Node
var menu: Dialog
var state: State:
    get: return game.state
var contact := 0
var _chosen := []
var _terms := {}

func _init(owner: Node, dialog: Dialog) -> void:
    game = owner
    menu = dialog

func social(peer: int) -> void:
    if state.trade:
        review()
        return
    if not Action.peer(state, peer) or Action.distance(state, peer) > 2.0:
        game.feedback("Select a player within 2 m to give or trade.")
        return
    contact = peer
    game.open("social", Catalog.entity(state.appearance(peer)), "Exchange    /    %.1f m" % Action.distance(state, peer))
    UI.note(menu.body, "A trade lets both players review the items before accepting.")
    UI.button(menu.body, "Offer a trade", offer, "Offer", true)
    UI.button(menu.body, "Give an item", gift, "Give")
    UI.line(menu.body)
    consent(menu.body)

func consent(parent: Node) -> void:
    UI.label(parent, "RECEIVING GIFTS", &"Tag")
    UI.note(parent, "Gifts start disabled each time you enter. This setting applies to all players.")
    var row := UI.row(parent)
    for enable in [true, false]:
        var label := "Enable" if enable else "Disable"
        # /gifts is intercepted privately on speech by the gateway.
        var text := "/gifts on" if enable else "/gifts off"
        UI.button(row, label + " gifts", game.send.bind([117, {"channel": 1, "text": text}]), label + "Gifts")

func gift() -> void:
    game.open("gift", "Give to " + Catalog.entity(state.appearance(contact)), "Exchange    /    Immediate transfer")
    UI.note(menu.header, "Giving sends the quantity directly. A bag includes its contents.")
    UI.button(menu.footer, "Back", social.bind(contact))
    for id in state.tree(State.DIRECT):
        var it := state.inventory[id]
        var row := UI.row(menu.body)
        UI.label(row, "    ".repeat(state.depth(id)) + Inventory.item_text(it), &"", true)
        if state.direct(id):
            var qty := UI.number(row, 1, it.qty, 1)
            UI.button(row, "Give", _give.bind(id, qty), "Give%d" % id)
    if not menu.body.get_child_count():
        UI.note(menu.body, "Nothing to give.")

func _give(id: int, qty: SpinBox) -> void:
    game.send(Action.give(state, contact, id, int(qty.value)))

func offer() -> void:
    _terms = state.trade
    _chosen = _terms.get("give", []).duplicate()
    game.open("offer", "Your offer", "Exchange    /    Whole stacks")
    UI.note(menu.header, "A bag includes its contents. Changing an offer clears both approvals.")
    if state.trade:
        UI.button(menu.footer, "Review", review)
    UI.button(menu.footer, "Send changes" if state.trade else "Send offer", _send, "SendOffer", true)
    for id in state.tree(State.DIRECT):
        var it := state.inventory[id]
        if state.direct(id):
            UI.check(menu.body, Inventory.item_text(it), _chosen.has(id), _select.bind(id)).name = "Stack%d" % id
        else:
            UI.note(menu.body, "    ".repeat(state.depth(id)) + Inventory.item_text(it))
    if not menu.body.get_child_count():
        UI.note(menu.body, "You can invite the other player to offer items.")

func _select(active: bool, id: int) -> void:
    if active:
        _chosen.append(id)
    else:
        _chosen.erase(id)

func _send() -> void:
    if is_same(_terms, state.trade):
        game.send(Action.offer(state, contact, _chosen.duplicate()))
    else:
        game.feedback("The offer changed. Review it again.")

func review() -> void:
    _terms = state.trade
    if not _terms:
        game.feedback("There is no active trade.")
        return
    contact = _terms.peer
    game.open("trade", "Trade with " + Catalog.entity(state.appearance(contact)),
        "Exchange    /    Both players must agree", 620, 520)
    UI.note(menu.header, "Accepting transfers these stacks as soon as both players agree.")
    _side("YOU GIVE", _terms.give, _terms.mine)
    UI.line(menu.body)
    _side("YOU RECEIVE", _terms.receive, _terms.theirs)
    UI.button(menu.footer, "Cancel trade", game.send.bind([113, {}]), "CancelTrade")
    UI.button(menu.footer, "Change", offer, "Counter")
    var accept := UI.button(menu.footer, "Accepted" if _terms.mine else "Accept",
        _accept.bind(_terms), "Accept", true)
    accept.disabled = _terms.mine or (_terms.give.is_empty() and _terms.receive.is_empty())

func _side(title: String, roots: Array, ready: bool) -> void:
    var tag := "Accepted" if ready else "Waiting"
    UI.label(menu.body, "%s    /    %s" % [title, tag], &"Tag")
    if roots.is_empty():
        UI.note(menu.body, "Nothing")
    for root in roots:
        _preview(root, 0)

func _preview(id: int, depth: int) -> void:
    var it := state.inventory[id]
    var label := Inventory.item_text(it) + "   ·   " + Inventory.item_detail(it)
    UI.label(menu.body, "    ".repeat(depth) + label, &"", true)
    if depth < 16:
        for child in state.inventory.values():
            if child.container == id:
                _preview(child.item, depth + 1)

func _accept(shown: Dictionary) -> void:
    if is_same(shown, state.trade) and not shown.mine:
        game.send([112, {}])
