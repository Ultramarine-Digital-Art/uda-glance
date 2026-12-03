<a id="en"></a>

# UDA additions to Glance

**English** · [中文](#zh)

> **English is the controlling text of this document.** The complete English version comes first;
> the Chinese translation follows below it. Where the two disagree, the English governs.

This fork adds five things to upstream Glance: identity from an authenticating reverse proxy,
visibility by group, a language switch, a theme that follows the system's light or dark setting, and
a drag-and-drop layout editor (a default for everyone and personal arrangements).
Everything else behaves as upstream documents it in [configuration.md](configuration.md).

## Identity from a trusted proxy

```yaml
auth:
  proxy:
    groups-header: X-Auth-Request-Groups   # required; turns the feature on
    groups-separator: ","                  # default ","
    user-header: X-Auth-Request-Email      # optional
    trusted-proxies: [127.0.0.1]           # required; addresses or CIDR ranges
    admin-groups: [/core]                  # optional; these groups see everything
```

- A request whose source address is not in `trusted-proxies` gets 403 for every page. Run Glance
  where only the proxy can reach it (for example on loopback), and make the proxy remove any copy
  of these headers sent by the client before it sets its own.
- `auth.proxy` cannot be combined with upstream's `auth.users`.
- A viewer whose request carries no groups sees only what has no `show-for-groups`.

## Visibility by group

`show-for-groups` takes a list of groups. An item is shown when the viewer holds at least one of
them, or holds an admin group; without the key the item is shown to everyone. It is accepted on:

| Where | Effect when hidden |
|---|---|
| a page | left out of the navigation; its URL answers 404 |
| any widget, including inside `group` and `split-column` | not rendered |
| a `monitor` site | not rendered; the widget's failure marker counts only visible sites |
| a `bookmarks` link | not rendered; a group left without links is not rendered |

Hidden items are removed on the server before rendering, so they never reach the browser. Widgets
still fetch their data for everyone (the cache is shared); only the output is filtered.

```yaml
pages:
  - name: Services
    columns:
      - size: full
        widgets:
          - type: monitor
            sites:
              - title: Website
                url: https://example.com
              - title: Game panel
                url: https://panel.example.com
                show-for-groups: [/qianye, /pixelusion]
  - name: Machines
    show-for-groups: [/core]
    columns: [...]
```

## Language switch

```yaml
i18n:
  default: zh              # used when the viewer has not chosen
  languages: [zh, en]      # order of the buttons; two or more turn the switch on
  labels: {zh: 中, en: EN}  # optional; these are the defaults for zh and en
  strings:
    en:                    # translations into en of strings written in the config
      团队应用: Team apps
```

- Buttons appear in the header and in the mobile menu. A choice is kept in the `lang` cookie (one
  year) and in `localStorage`, and the page reloads in that language. The server renders the page in
  the chosen language, so the other language never shows first; `<html lang>` and
  `Content-Language` follow it.
- Translation is applied after rendering: a text node, or a `title`, `alt`, `aria-label` or
  `placeholder` attribute, is replaced when its whole trimmed text (inner whitespace collapsed) is a
  key of `strings.<language>`. Script and style contents are never changed. Put each translatable
  word of a mixed line in its own element (for example in a `custom-api` template).
- Glance's own interface words (monitor status, "All sites are online", "Logout") are English and
  come with a built-in Chinese dictionary; entries in `strings.zh` override it.

## Theme that follows the system

`theme.follow-system: true`: until the viewer picks a theme in the picker, a page whose default
theme is dark switches to the built-in `default-light` preset when the system prefers light (and a
light default switches to `default-dark`). The switch runs in the head, before the body is painted.

## Drag-and-drop layout

```yaml
layout:
  file: /app/state/layout.json   # must be writable; turns the editor on (needs auth.proxy with user-header)
```

- Every signed-in viewer (the proxy sends `user-header`) gets an "Edit layout" button in the desktop
  header. In edit mode a card is moved by the handle above it, within its column or to another
  column. `monitor` items sit in slots like apps on a phone's home screen: drop an item on an empty
  slot to put it there, or on another item to swap the two, also across `monitor` cards on the same
  page. Empty slots stay where they are (cards narrower than 600 px list items without them). Links
  do not open while editing.
- Two levels. "Save for me" keeps a personal arrangement for that viewer; "Use the default layout"
  drops it. Viewers in an admin group also get "Save as the default for everyone" and "Reset the
  default for everyone" (back to the config order); saving or resetting the default also drops the
  admin's own personal arrangement of the page. A personal arrangement stays when the default
  changes. Visibility by group applies to every arrangement: a viewer's hidden items are not shown,
  and the items after them move up.
- Arrangements are stored per page in `layout.file`, personal ones under a hash of the user name
  (the file holds no names or e-mail addresses), and applied when the config is loaded. Cards are
  identified by title, items by card title and item title, so renaming one in the config drops its
  saved position. Anything an arrangement does not mention (for example an entry added to the config
  later) appears at its configured position; a saved column arrangement is ignored when the page's
  number of columns changes.
- Only top-level cards and `monitor` items can be moved; head widgets, children of `group` or
  `split-column`, and `bookmarks` links keep the config order.
- Saving is `POST /api/layout/{page}` (`{"scope": "personal" | "default", ...}`) from a signed-in
  viewer through a trusted proxy, with the header `X-Glance-Layout: 1`; `default` needs an admin
  group, and requests from other sites (`Sec-Fetch-Site`, `Origin`) are refused. The file is
  replaced atomically. Dragging uses [SortableJS](https://github.com/SortableJS/Sortable) 1.15.6
  with its swap plugin (MIT, `internal/glance/static/js/vendor/`).

## Where it runs in UDA

uda-vm, behind the uda-access gateway at `https://services.ultramarinedigitalart.com`; see
`AGENTS.md` for deployment and `uda-udaserver` `config/default/uda-glance/` for the live config.

--------------------------------------------------------------------------------

<a id="zh"></a>

# UDA 对 Glance 的补充

[English](#en) · **中文**

> **本文以英文为准。** 上方为完整英文版本，以下为中文译文；两者不一致时以英文版本为准。

本 fork 在上游 Glance 上加了五项功能：从做认证的反向代理读取身份、按组决定可见内容、界面语言切换、跟随系统浅色或深色的主题，以及拖拽排版。其余行为与上游
[configuration.md](configuration.md) 所述一致。

## 从受信代理读取身份

配置见上方英文部分的 `auth.proxy` 示例。

- 来源地址不在 `trusted-proxies` 里的请求，所有页面都返回 403。Glance 应部署在只有代理能访问的位置（例如只监听回环地址），代理在设置自己的身份头之前要删掉客户端带来的同名请求头。
- `auth.proxy` 不能和上游的 `auth.users` 同时使用。
- 请求里没有任何组的访问者，只能看到没有设置 `show-for-groups` 的内容。

## 按组可见

`show-for-groups` 是一个组列表。访问者至少属于其中一个组，或属于管理员组，才显示该项；不写这个键则对所有人显示。可以写在：

- 页面上：隐藏时不出现在导航里，直接访问其地址返回 404；
- 任意组件上，包括 `group`、`split-column` 里的子组件：隐藏时不渲染；
- `monitor` 的站点上：隐藏时不渲染，组件的故障标记只统计可见站点；
- `bookmarks` 的链接上：隐藏时不渲染，链接全被隐藏的分组也不渲染。

隐藏的内容在服务器端渲染前就被去掉，不会发到浏览器。组件仍然为所有人统一抓取数据（缓存共用），只过滤输出。

## 语言切换

配置见上方英文部分的 `i18n` 示例。

- 切换按钮在顶栏和手机菜单里。选择保存在 `lang` cookie（一年）和 `localStorage`，页面随即按该语言重新加载。页面由服务器按所选语言渲染，不会先闪出另一种语言；`<html lang>` 和 `Content-Language` 随之变化。
- 翻译在渲染之后进行：文本节点，或 `title`、`alt`、`aria-label`、`placeholder` 属性，其去掉首尾空白（中间空白合并）后的完整文字若是 `strings.<语言>` 的键，就被替换。脚本和样式内容不改。一行里混有可翻译词时，把每个词放进单独的元素（例如在 `custom-api` 模板里）。
- Glance 自带的界面文字（monitor 状态、"All sites are online"、"Logout"）是英文，附带内置中文词典；`strings.zh` 里的条目可覆盖它。

## 跟随系统的主题

`theme.follow-system: true`：访问者在主题选择器里选定主题之前，默认主题为深色的页面在系统偏好浅色时切换到内置 `default-light` 预设（默认浅色则切到 `default-dark`）。切换在 head 里执行，早于页面绘制。

## 拖拽排版

配置见上方英文部分的 `layout` 示例：`layout.file` 必须可写，设置后开启排版功能（需要 `auth.proxy` 的 `user-header`）。

- 每个已登录的访问者（代理传了 `user-header`）都在桌面版顶栏看到「调整排版」按钮。进入排版后，拖动卡片上方的把手可在本列内或跨列移动卡片。`monitor` 条目像手机主屏上的 App 一样放在格子里：拖到空位就放在那里，拖到另一个条目上则两者互换，也可以拖进同一页的另一张 `monitor` 卡片。空位会保留（宽度不足 600 px 的卡片单列显示，不显示空位）。排版时点链接不会打开。
- 两级排版。「保存（仅自己）」为该访问者保存个人排版，「恢复默认排版」放弃个人排版。管理员组的访问者另有「保存为全员默认」和「重置全员默认」（回到配置文件里的顺序）；保存或重置全员默认时，同时清掉该管理员自己在本页的个人排版。全员默认改变后，已有的个人排版保持不变。按组可见对所有排版生效：访问者看不到的条目不显示，其后的条目依次前移。
- 排版按页保存在 `layout.file`，个人排版以用户名的哈希为键（文件里没有用户名或邮箱），加载配置时应用。卡片按标题识别，条目按卡片标题加条目标题识别，所以在配置里改名会丢掉它保存的位置。排版里没提到的内容（例如之后才加进配置的条目）出现在配置中的位置；页面列数变了，保存的分列方式不再生效。
- 只能移动顶层卡片和 `monitor` 条目；head 组件、`group` 与 `split-column` 里的子组件、`bookmarks` 链接保持配置顺序。
- 保存走 `POST /api/layout/{page}`（`{"scope": "personal" | "default", ...}`），须为经受信代理的已登录访问者，并带请求头 `X-Glance-Layout: 1`；`default` 需要管理员组，来自其他站点的请求（`Sec-Fetch-Site`、`Origin`）被拒绝。文件以原子方式替换。拖拽使用 [SortableJS](https://github.com/SortableJS/Sortable) 1.15.6 及其 swap 插件（MIT，`internal/glance/static/js/vendor/`）。

## 在 UDA 的部署

部署在 uda-vm，经 uda-access 网关从 `https://services.ultramarinedigitalart.com` 访问；部署方式见 `AGENTS.md`，线上配置见 `uda-udaserver` 的 `config/default/uda-glance/`。
