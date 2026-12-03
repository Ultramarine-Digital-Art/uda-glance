// UDA: drag-and-drop layout editor (served to signed-in viewers, see layout.go).
// Cards move between columns by their handle. Monitor items sit in slots like apps on a phone's
// home screen: dropping an item on an empty slot puts it there, dropping it on another item swaps
// the two, also across monitor cards. "Save for me" keeps a personal arrangement; admins can also
// save the default everyone gets.
(function () {
    "use strict";

    var GAP = "~gap";
    var editing = false;

    function message(name) {
        var element = document.querySelector('[data-layout-msg="' + name + '"]');
        return element ? element.textContent.trim() : name;
    }

    function pageContent() {
        return document.getElementById("page-content");
    }

    function columns() {
        return Array.prototype.slice.call(pageContent().querySelectorAll(".page-columns > .page-column"));
    }

    function itemLists() {
        return Array.prototype.slice.call(
            pageContent().querySelectorAll(".page-column > .widget-type-monitor[data-layout-key] .widget-content > ul")
        );
    }

    function keysOf(container) {
        return Array.prototype.slice.call(container.children)
            .filter(function (e) { return e.dataset && e.dataset.layoutKey; })
            .map(function (e) { return e.dataset.layoutKey; });
    }

    function collect() {
        var items = {};
        itemLists().forEach(function (list) {
            items[list.closest(".widget").dataset.layoutKey] = keysOf(list);
        });
        return { columns: columns().map(keysOf), items: items };
    }

    function makeGap(list) {
        var gap = document.createElement(list.firstElementChild && list.firstElementChild.tagName === "DIV" ? "div" : "li");
        gap.className = "monitor-gap";
        gap.dataset.layoutKey = GAP;
        gap.setAttribute("aria-hidden", "true");
        return gap;
    }

    // Fill the last row and add one empty row, so there is always somewhere to drop. The number of
    // columns is frozen first, as adding children would otherwise change it.
    function padWithGaps(list) {
        var perRow = getComputedStyle(list).gridTemplateColumns.split(" ").filter(Boolean).length || 1;
        list.style.setProperty("--columns-per-row", perRow);
        var count = list.children.length;
        var target = Math.ceil(count / perRow) * perRow + perRow;
        for (var i = count; i < target; i++) list.appendChild(makeGap(list));
    }

    function start() {
        if (editing || !document.getElementById("page").classList.contains("content-ready")) return;
        editing = true;
        document.body.classList.add("layout-editing");

        columns().forEach(function (column) {
            column.querySelectorAll(":scope > .widget[data-layout-key]").forEach(function (widget) {
                var grip = document.createElement("div");
                grip.className = "layout-grip";
                grip.setAttribute("aria-hidden", "true");
                widget.insertBefore(grip, widget.firstChild);
            });
            Sortable.create(column, {
                group: "layout-widgets",
                handle: ".layout-grip",
                draggable: ".widget[data-layout-key]",
                animation: 150,
                ghostClass: "layout-ghost",
            });
        });

        itemLists().forEach(function (list) {
            padWithGaps(list);
            Sortable.create(list, {
                group: "layout-items",
                draggable: "[data-layout-key]",
                swap: true,
                swapClass: "layout-swap-target",
                animation: 150,
                ghostClass: "layout-ghost",
                onEnd: function () {
                    // Keep a free row at the end of every card.
                    itemLists().forEach(function (l) {
                        var perRow = parseInt(l.style.getPropertyValue("--columns-per-row"), 10) || 1;
                        var trailing = 0;
                        for (var e = l.lastElementChild; e && e.dataset.layoutKey === GAP; e = e.previousElementSibling) trailing++;
                        while (trailing < perRow) { l.appendChild(makeGap(l)); trailing++; }
                    });
                },
            });
        });

        document.querySelector(".layout-bar").hidden = false;
    }

    function send(body) {
        var status = document.querySelector(".layout-status");
        status.textContent = "";
        document.querySelectorAll(".layout-bar button").forEach(function (b) { b.disabled = true; });

        return fetch(pageData.baseURL + "/api/layout/" + encodeURIComponent(pageData.slug), {
            method: "POST",
            credentials: "same-origin",
            headers: { "Content-Type": "application/json", "X-Glance-Layout": "1" },
            body: JSON.stringify(body),
        }).then(function (response) {
            if (!response.ok) throw new Error(response.status);
            location.reload();
        }).catch(function () {
            status.textContent = message("failed");
            document.querySelectorAll(".layout-bar button").forEach(function (b) { b.disabled = false; });
        });
    }

    document.addEventListener("click", function (event) {
        if (editing && event.target.closest("#page-content a")) event.preventDefault();
    }, true);

    document.addEventListener("click", function (event) {
        var target = event.target.closest && event.target.closest("[data-layout-action]");
        if (!target) return;

        var body;
        switch (target.dataset.layoutAction) {
            case "edit":
                start();
                break;
            case "cancel":
                location.reload();
                break;
            case "save":
                body = collect();
                body.scope = "personal";
                send(body);
                break;
            case "save-default":
                if (!window.confirm(message("confirm-save-default"))) return;
                body = collect();
                body.scope = "default";
                send(body);
                break;
            case "reset":
                if (window.confirm(message("confirm-reset"))) send({ scope: "personal", reset: true });
                break;
            case "reset-default":
                if (window.confirm(message("confirm-reset-default"))) send({ scope: "default", reset: true });
                break;
        }
    });
})();
