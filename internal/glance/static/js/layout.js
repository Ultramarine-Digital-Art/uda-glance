// UDA: drag-and-drop layout editor (served only to viewers who may edit, see layout.go).
// Cards move between columns by their grip; monitor items move by dragging the item itself, also
// into another monitor card. Saving sends the whole arrangement; the server applies it for everyone.
(function () {
    "use strict";

    var editing = false;
    var sortables = [];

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

    function blockLinks(event) {
        if (editing && event.target.closest("#page-content a")) {
            event.preventDefault();
        }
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
            sortables.push(Sortable.create(column, {
                group: "layout-widgets",
                handle: ".layout-grip",
                draggable: ".widget[data-layout-key]",
                animation: 150,
                ghostClass: "layout-ghost",
            }));
        });

        itemLists().forEach(function (list) {
            sortables.push(Sortable.create(list, {
                group: "layout-items",
                draggable: "[data-layout-key]",
                animation: 150,
                ghostClass: "layout-ghost",
                fallbackOnBody: true,
                swapThreshold: 0.65,
            }));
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

    document.addEventListener("click", blockLinks, true);

    document.addEventListener("click", function (event) {
        var target = event.target.closest && event.target.closest("[data-layout-action]");
        if (!target) return;

        switch (target.dataset.layoutAction) {
            case "edit":
                start();
                break;
            case "save":
                send(collect());
                break;
            case "cancel":
                location.reload();
                break;
            case "reset":
                if (window.confirm(message("confirm-reset"))) send({ reset: true });
                break;
        }
    });
})();
