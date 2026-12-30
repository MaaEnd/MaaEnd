# Development Manual - MapNavigator Path Navigation System

MapNavigator is MaaEnd's pathfinding component: given a target position, it plans a route automatically and drives the character there.

Path coordinates are obtained by clicking on the map in the companion tool `/tools/MapNavigator`; writing them by hand is not recommended.

- [Quick Start](#quick-start)
- [Companion Tool](#companion-tool)
- [Target-Based Pathfinding: `NAVMESH`](#target-based-pathfinding-navmesh)
- [Recording a Full `path`](#recording-a-full-path)
- [`path` Data Format](#path-data-format)
- [Node Parameters](#node-parameters)
- [How `NAVMESH` Pathfinding Works](#how-navmesh-pathfinding-works)
- [Collecting and Digging `COLLECT` / `DIG`](#collecting-and-digging-collect--dig)
- [Async Interaction `INTERACT`](#async-interaction-interact)
- [Practical Tips](#practical-tips)

## Quick Start

Getting the character to a given position takes five steps:

1. **Start the tool**: run `uv run map-navigator` from the project root. The browser opens automatically and enters `路径编辑` (Path Editing) mode by default.
2. **Select the tier**: click the button showing the current basemap / tier at the right end of the map's top toolbar, and in `选择底图与层级` (Select Basemap and Tier) choose the basemap / tier where the target is.
3. **Mark the target**: choose `添加/选择` (Add/Select) and click the target position on the map. Manually added waypoints default to `NAVMESH`; only points produced by recording a live trajectory default to `RUN`.
4. **Copy**: click `复制路径` (Copy Path).
5. **Paste**: paste it into the Pipeline node.

```json
{
    "GotoTarget": {
        "recognition": "DirectHit",
        "action": "Custom",
        "custom_action": "MapNavigateAction",
        "custom_action_param": {
            "path": [
                {
                    "action": "NAVMESH",
                    "target": [
                        720,
                        630
                    ]
                }
            ]
        }
    }
}
```

The node needs no start point, intermediate points, or `zone_id`; at runtime the route is planned automatically from the current localization. When the target is on a layered basemap, the tool also exports the `target_tier` field.

Exception: when the route contains mechanisms such as interactions, map transitions, or jump platforms, `NAVMESH` cannot infer these semantics; use a [recorded path](#recording-a-full-path) instead.

---

## Companion Tool

The tool produces the coordinates, and MapNavigator moves according to them. The tool is a local FastAPI backend (listening only on `127.0.0.1`) plus a browser frontend, and opens the page automatically on startup; see [`tools/MapNavigator/README.md`](../../../../tools/MapNavigator/README.md) for details.

To start it:

```powershell
uv run map-navigator
```

Use `--port PORT` to select the preferred port and `--no-browser` to suppress opening the browser:

```powershell
uv run map-navigator --port 9000 --no-browser
```

The service always listens only on `127.0.0.1`. Run `uv run map-navigator --help` for the complete startup options.

Tabs at the top of the workspace card in the left column switch between four workspaces: `路径编辑` (Path Editing), `断言` (Assert), the read-only `日志分析` (Log Analysis), and `禁区` (No-Go Zones):

| Workspace | Operation | Exported Content |
| ---------- | ------------------------------------------ | ------------------------------------------------ |
| `路径编辑` (Path Editing) | Add `NAVMESH` targets by hand, or connect to the game to record a `RUN` trajectory; edit actions and plan the current segment with runtime semantics | Copies the full `path` by default; in zipline mode, copies the full `custom_action_param` |
| `断言` (Assert) | Drag out a rectangular area, then move and resize it with the box and its edge and corner handles | Copies a `MapLocateAssertLocation` node, or only the Environment Monitoring `NavAssert` coordinates |
| `日志分析` (Log Analysis) | Import `maafw*.log` or `maafw*.log.gz` from `cpp-algo/debug/` or a MaaEnd `-partNN.zip` file locally and replay walking/zipline decisions on the matching basemap | No export; shows cost calculations, raw reasons, zipline snapshots, and actual landing records |
| `禁区` (No-Go Zones) | Use `圈禁区` (Draw No-Go Zone) to outline polygonal areas on the map that the planner must not enter | Nothing to copy; `保存并重载` (Save and Reload) writes them back to `assets/data/MapNavigator/nogo_zones.json` |

The connection settings and live test runs sit in the live card at the top of the left column, shown in every workspace except `日志分析` (Log Analysis); recording is only available in `路径编辑` (Path Editing), and a test run in `断言` (Assert) only checks the current assert box once with `MapLocateAssertLocation`. `日志分析` does not connect to the game: entering that workspace hides the live card and the live position and pauses connection status probing. Switching workspaces keeps the author route, but leaving `断言` clears the current assert box. All four modes share the `图层` (Layers) panel in the map's top toolbar: the `底图` (Basemap), `NAVMESH 网格` (NAVMESH Mesh), and `滑索架` (Zipline Pylons) toggles persist across modes and are saved in the browser, while the log-specific path, trajectory, and zipline decision annotations appear as an extra group in the same panel only in log mode.

`路径编辑` (Path Editing) covers both ways of using MapNavigator: clicking by hand produces `NAVMESH` targets that the runtime pathfinds to, and live recording produces `RUN` points that are executed along the trajectory. The two can be mixed within the same `path` array — use `NAVMESH` for long-distance movement, and recorded points and action points for the local segments that need precise semantics.

The `断言` (Assert) mode produces [MapLocator](./map-locator.md) area-check nodes, used to confirm that the character is at the expected position before navigating. Drag on empty space to redraw the rectangle, drag the existing box to move it, and drag the handles on its four edges or four corners to resize it.

`日志分析` (Log Analysis) extracts every `MapNavigateAction` call and distinguishes the author's path hints, the walking plan actually adopted, the walking baseline that lost to ziplines, and the zipline hops that were actually launched and confirmed to have landed. When a run fails, the page directly shows the termination reason, error description, and key values recorded by the runtime, and lists the most recent zipline abandonment record as a preceding recovery event; a segment that did not fail lists its most recent recovery event on a separate card; unknown reasons keep their raw identifier instead of being guessed by the frontend. A run that evaluated a start floor hint gets an extra `起跑层提示` (Start Floor Hint) decision card in its first segment, showing the hint source, the height, and whether it was taken. The page also extracts the successful MapLocator coordinates (`status=0`) from the `PositionProvider` logs to draw the measured ground trajectory; zipline flights and localization gaps break the polyline instead of being filled with predicted positions. When all ZIP parts of the same log bundle are selected directly, the page decompresses the cpp-algo logs one by one and reads the `record/Ziplines.json` of the same group: zipline pylons that this run's logs can locate are shown as numbered dots, while same-map zipline pylons from the snapshot appear as purple diamonds with a dark outline as the candidate background. By default, clicking a point on the map shows the details of an author point, planned point, measured point, or zipline pylon; the floating detail card appears at the top right of the map only after something is hit. To measure distances, first click `滑索架测距` (Zipline Pylon Distance) in the map's top toolbar (it stays disabled until `滑索架` (Zipline Pylons) is checked in `图层` (Layers)); once the measuring card appears, select the two zipline pylons A / B in turn. Point details and measurement results are independent of each other, and dragging the map still pans; leaving the measuring tool only hides the result card and does not clear the existing A / B. Skland records the zipline pylon center, so the map and the floating card use the same algorithm as the runtime to show the 3D world span between the two pylon centers, the horizontal distance, the height difference, and the basemap pixel distance. When the two are of the same type, share the same `level_id`, and the span does not exceed `max_span`, the page marks them as geometrically connectable. This check does not cover power supply, reachability, disabled edges, or cost planning; the actual choice is still determined by the run log. The log does not record the full planned polylines for approaching the boarding point and leaving the last zipline of a zipline combination, so the page still uses clearly labeled dashed lines for the estimated endpoint connections and never passes them off as planned or measured trajectories. Files are read only locally in the browser; log mode cannot modify routes or start live test runs.

`禁区` (No-Go Zones) is for outlining virtual no-go zones that the planner must not enter: choose `圈禁区` (Draw No-Go Zone), click on the map to place the vertices one by one, and double-click or press `Enter` to close the ring; once an existing zone is selected, drag its vertices, edges, or interior to adjust its shape and position, and press `Delete` to delete the selected vertex or zone. A zone drawn on the base map applies to every layer; to block a single layer only, switch to that tier first and then draw. `保存并重载` (Save and Reload) writes them back to `assets/data/MapNavigator/nogo_zones.json` and reloads the navmesh used by the tool's preview, with the reload result shown in the status bar; previews already on screen were planned with the old table, so back in `路径编辑` (Path Editing) the route is re-planned automatically if `自动展开` (Auto Expand) is checked, otherwise click `重新展开` (Re-expand). The runtime `MapNavigateAction` reads the same table, but each agent process reads it only once, when it first loads a map's navmesh, and never re-reads it: a running MaaEnd needs a restart; during a test run, `F4` only stops the current round, and pressing `结束会话 (F4)` (End Session) while idle ends the session, after which a new test run picks up the change. The planner treats a zone as a wall, and when the start or the end lies inside a zone, planning fails outright instead of handing over to fallbacks such as blind walking.

Both `路径编辑` (Path Editing) and `断言` (Assert) can connect to the game directly and mark the current position as a reference point. In `路径编辑` the marker is read-only and does not add an author waypoint; when the existing path and the localization result are on different basemaps, the current segment is not forcibly switched. After recording starts in `路径编辑`, the bottom of the page keeps refreshing the coordinates, the area, and the orientation measured by MapLocator (`0°` is north, `90°` is east).

In map interaction, `Esc` always means "cancel the current operation or selection" and never deletes author content; when the `图层` (Layers) panel is open, it closes the panel first. The behavior in each view:

| View | `Esc` |
| --- | --- |
| `路径编辑` (Path Editing) 2D | Clears the quick test first; otherwise cancels the author waypoint or planning start selection, the temporary point-picking tool, zipline details, or the measurement selection |
| `路径编辑` 3D | Releases the pointer first when spectator mode has captured it; otherwise cancels the current 3D point selection |
| `断言` (Assert) | While dragging, reverts the current move, resize, or redraw; after dragging, deselects the assert box and hides its handles while keeping the rectangle; zipline details or measurements are also cleared, returning to the assert editing tool |
| `日志分析` (Log Analysis) | Cancels point details or zipline measurement, keeping the imported log data |
| `禁区` (No-Go Zones) | While drawing, discards the zone being drawn; otherwise cancels the vertex selection first, then the zone selection |

Only `Delete` deletes the selected author waypoint, planning start, or assert box; `清除断言` (Clear Assert) in the sidebar clears the rectangle directly without selecting it first. After the assert box is deselected, click the box to select it again and continue adjusting.

---

## Target-Based Pathfinding: `NAVMESH`

This is the node from [Quick Start](#quick-start): its point is placed by hand in the path editor and exported with `复制路径` (Copy Path).

Only one `target` is needed: no start point, intermediate points, or `zone_id`. At runtime, the character's area and position are determined from the current localization, and a feasible route is planned on the map's triangle-face data (BaseNav).

The character's position and orientation all come from [MapLocator](./map-locator.md)'s per-frame recognition; MapNavigator is only responsible for reaching the target.

The tool preview and the runtime read the same data and use the same algorithm, so in regular scenarios the previewed route matches the runtime planning result, and you can judge from the preview whether the target is reachable (for how the preview can still differ from actual execution, see [How `NAVMESH` Pathfinding Works](#how-navmesh-pathfinding-works)). This form is already used in production routes such as Auto Collect and Environment Monitoring.

### Tier Coordinate Frame: `target_tier`

For `NAVMESH`, omitting `target_tier` means that `target` is interpreted in **base-map coordinates**, i.e. the default behavior described above. For ordinary coordinate waypoints, omitting it preserves the historical coordinate interpretation without adding a conversion.

In a layered basemap (tier), each layer is an independent coordinate system: the same `[123, 456]` on the base and on a tier are two different locations. In this case, add a `target_tier` field to the node to declare which layer the `target` belongs to:

```json
{
    "action": "NAVMESH",
    "target": [
        81.77,
        108.72
    ],
    "target_tier": "ValleyIV_L1_171"
}
```

- `target`: the coordinate clicked directly in the tool after switching to that tier's basemap, without manually converting it to base coordinates.
- `target_tier`: the area name of that layer, i.e. the name after the colon in `id:name` in the tool's tier selection.
- At runtime, the affine transformation baked into the `.nav` projects it back to the base coordinate system, and the landing point is snapped according to that layer's floor height.

Ordinary coordinate actions can use the same object form to declare that point's coordinate frame directly:

```json
{
    "action": "RUN",
    "target": [
        98.4,
        111
    ],
    "target_tier": "Wuling_L4_330"
}
```

This form applies to `RUN / SPRINT / JUMP / FIGHT / INTERACT / PORTAL / TRANSFER / JUMP_PAD / COLLECT / DIG / FIND / TRIGGER`, as well as `HEADING` with a `target`. `target_tier` **only interprets the coordinate of the current node**: it does not switch zones, does not change the context of following nodes, and cannot replace the `ZONE` / `PORTAL` required for an actual area transition.

The field also supports camelCase `targetTier`. An unknown tier on `NAVMESH` keeps the compatibility behavior of logging a warning and treating the target as base coordinates. An ordinary coordinate point that explicitly declares a nonexistent tier fails outright instead of silently moving toward the wrong location.

Points with a declared tier are also used to detect falls: if the character drops off that tier and two jumps do not free it, the navigator gets back onto the route before continuing, at most 2 times per navigation; if getting back up needs an interaction and that fails, the navigation fails.

### Overlapping Deck Target: `target_deck_y`

The game is three-dimensional, the map is not: a walkway, a bridge and a rooftop can all sit on the same `target`. Without `target_deck_y` the planner treats every walkable surface in the target cell as a goal and **stops at whichever it reaches first**. Stacked surfaces usually belong to the same connected component so nothing fails, and the two-dimensional arrival check passes either way — which makes landing on the wrong deck completely silent.

`target_deck_y` declares which walkable surface the `target` sits on. The value is that surface's **world height**:

```json
{
    "action": "NAVMESH",
    "target": [
        358.8,
        238.8
    ],
    "target_deck_y": 265.37
}
```

- Read the number from the MapNavigator GUI: click the target and the `选中对象` (Selected Object) card in the top-right corner of the map lists the overlapping decks; selecting one highlights that deck on the canvas, and the `选择` (Select) button writes the value into the field. Do not estimate it by hand.
- A deck matches when it is the nearest surface and within 2px (measured spacing between adjacent decks is 8–9px). When nothing matches, the route fails with `target deck is unreachable` — it does not fall back to the cell-level search and is not absorbed by the blind-walk fallback. Failing loudly beats silently walking onto another deck.
- Points with a single surface do not need it; the GUI hides the list when there is no overlap.
- The field also supports camelCase writing `targetDeckY`, and can be combined with `target_tier`.

A declaration applies to its own waypoint only: **it pins which deck that leg stops on, while which deck the start stands on is worked out by the planner from the start's own height**. A leg can therefore go from a rooftop down to a walkway or the other way round with no declaration on the start side — and re-planning starts from the live localization, which has no deck to begin with.

When several walkable surfaces are stacked under the start, the first plan of a run also consults two automatic hints; authors do not write any field for them:

- The previous navigation stopped on a goal that declares `target_deck_y`: it succeeded, triggered no recovery, and the goal is followed only by a `TRIGGER` that waits in place or an asynchronous `INTERACT` with `interact_rec`. A run that starts within 120 seconds, in the same zone, and within 2px of that spot reuses that deck; the record is used once.
- When the player stands within 2px of a teleport spawn, the spawn height recorded in the data pack is used.

A hint is taken only when there are at least two decks underfoot, one of them is within 1 of the hint's height, and it agrees with the minimap tier. It affects only the first plan; re-planning is unchanged. Whenever a hint is found, taken or not, one `Start floor hint.` line is logged, which log analysis shows as `起跑层提示` (Start Floor Hint).

### Applicability

`NAVMESH` only handles movement and does not infer business semantics. When the route contains interactions, map transitions, jump platforms, or external teleports, they must be annotated explicitly in `path`; in that case, use the recording method in the next section. Rope lifts, bamboo rafts, lifters, fixed-landing jump pads and lotus pads are the exceptions: the planner hooks up rope lifts that start out lowered, bamboo rafts between docks, lifters, jump pads with a fixed landing and lotus pads across water, and inserts the matching interactions or `JUMP_PAD` points itself, see [Rope lifts](#rope-lifts), [Bamboo rafts](#bamboo-rafts), [Lifters](#lifters), [Jump pads](#jump-pads) and [Lotus pads](#lotus-pads).

---

## Recording a Full `path`

### Recording Preparation

1. The project development environment has been configured, especially that `install/agent/cpp-algo.exe` and `install/maafw` are usable.
2. uv is installed; from the project root, `uv run map-navigator` prepares Python and dependencies automatically from `pyproject.toml`.
3. **Windows** requires **running as administrator**; otherwise, the `G` / `X` hotkeys cannot be received when the game (an administrator process) is in the foreground. `main.py` will automatically detect this and prompt a UAC elevation request at startup.
4. **macOS**: On the first run, authorize the current terminal or the uv-managed Python interpreter in **System Settings → Privacy & Security → Input Monitoring**; otherwise, global hotkeys will not work.
5. If using `Win32` connection, the game is already started and the window is **not minimized**; if using `ADB` connection, `adb` is available and the device appears in the list after `检测并刷新设备` (Detect and Refresh Devices).
6. The current character is standing near the starting point of the route you want to record.

### Recording

In `路径编辑` (Path Editing) mode, choose the connection method, wait until the connection status shows success, then click `开始录制` (Start Recording), switch back to the game, and walk through once the way you want the route to be executed automatically. While the connection probe has not succeeded, the `开始录制`, `开始试跑 (F3)` (Start Test Run), and `标记当前位置` (Mark Current Position) buttons stay disabled.

There are two hotkeys during recording:

| Hotkey | Function |
| ---- | -------------------------------------------------------------- |
| `G` | Copies the current coordinates to the clipboard as `[x, y]`; does not affect the recorded data and can be pressed anytime |
| `X` | Forcibly inserts a **strict arrival point** at the current position |

`X` is used to mark key locations (interaction points, jump platform landing points, etc.) to ensure that the coordinate is recorded and marked as strict arrival. It only affects arrival precision and does not make the node required automatically; when the node really must not be skipped, also check `路径必经` (Required Waypoint) in the editor.

Points with stronger business semantics such as `FIGHT`, `TRANSFER`, and `HEADING` **are not determined automatically during recording**; change them manually on the page after stopping the recording.

After you click `停止录制` (Stop Recording), the tool organizes the raw trajectory: it normalizes it into the canonical format, marks the points on both sides of a cross-map boundary as `PORTAL` (a switch between a tier and the basemap of the same map is not marked), and displays it segmented by area.

### Editing Path Points

- View: scroll to zoom, and drag the view with the `平移` (Pan) tool (or hold `Alt`).
- Mesh and reference point: the page shows the navmesh mesh for the current basemap / tier; you can connect to the game to mark the current position as a read-only reference point, which does not insert a waypoint. The basemap and mesh can be shown or hidden in the shared `图层` (Layers) panel in the map's top toolbar; the same state also applies to `断言` (Assert) and `日志分析` (Log Analysis).
- 2D / 3D view: switch views in the map's top toolbar. 2D is the authoritative view for route editing and planning preview; 3D shows the current mesh read-only at the real heights from the NMSH and follows the `NAVMESH 网格` (NAVMESH Mesh) toggle in `图层` (Layers). After switching to 3D, choose `3D 视角导航` (3D View Navigation) in the left sidebar: the default `观察者漫游` (Spectator Roam) mimics Minecraft's spectator mode — click the canvas to capture the pointer, after which the mouse turns the view directly, `W` / `A` / `S` / `D` move along the horizontal projection of the line of sight, `Space` rises and `Shift` descends, the scroll wheel adjusts the roaming speed in sync with the `漫游速度` (Roam Speed) slider on the left, a click reads the `[u, v]` and height under the crosshair, and `Esc` releases the pointer; a hint at the bottom of the canvas always shows the operations currently available, and keys have no effect while the pointer is not captured. `轨道环绕` (Orbit) rotates around the mesh point straight ahead of the line of sight with a left-button drag, pans with a right- or middle-button drag, zooms with the scroll wheel, and reads the coordinate and height with a left click; WASD and the rise/descend keys only take effect after spectator mode has captured the pointer. Both modes can fit the view. In 3D, trajectories from live test runs and real-time localization are lifted onto navmesh walkable surfaces: when several walkable surfaces lie under the starting point, the canvas pops up a height choice; after that, each point takes a surface from the connected neighborhood of the previous point's surface, takes the surface closest in height when none is connected, and keeps the previous point's height when off the mesh. 3D does not modify the author route; with `最终计划路径` (Final Planned Path) checked it also draws the planned path, using the per-point heights from the planning result and the mesh surface height where a point has none; leaving `路径编辑` (Path Editing) switches back to 2D automatically.
- Path points: first select the path's basemap and tier; `添加/选择` (Add/Select, key `1`) adds `NAVMESH` targets by hand and is also used to select and drag points; `框选` (Box Select, key `2`) selects multiple points with a box. Click `取消选择` (Deselect) in the details at the top right, press `Esc`, or click empty map space in box-select mode to clear the selection; only `Delete` deletes the selected objects. Trajectory points from live recording stay `RUN`.
- Properties: after selecting a point, set its `动作类型` (Action Type), `严格模式` (Strict Mode), and `路径必经` (Required Waypoint), then click `应用属性` (Apply Properties) to apply them.
- Coordinate tier: when a point's coordinate comes from a tier basemap, click `坐标层级` (Coordinate Tier) and choose that tier in the `选择路点坐标层级` (Select Waypoint Coordinate Tier) picker that opens; keeping `使用旧坐标` (Use Legacy Coordinates) keeps the legacy coordinate semantics.
- Overlapping decks: when a single `NAVMESH` waypoint is selected and its coordinate sits over several walkable surfaces, the `选中对象` (Selected Object) card in the top-right corner of the map lists each layer; click a height to preview that layer, and click `选择` (Select) to write `target_deck_y`. Moving the point, switching its coordinate tier, or changing it to another action clears the old value, so the floor declaration of the old position is not carried over to the new target.
- Cross-area routes are displayed segmented by area, making it easy to check whether the points before and after a map transition are reasonable.
- Route planning: `两点测线` (Two-Point Test) in the map's top toolbar (the quick test) verifies any two points directly. The first click sets a temporary `S`, the second sets a temporary `G` and plans automatically with runtime semantics, and a third click starts over from a new `S`; `Esc`, `Delete`, or `清除线路` (Clear Route) clears the temporary points and the result. An end point on a layered basemap automatically carries the current `target_tier`. The temporary S/G never enter the author `path`, the undo stack, the copied result, or live test runs. The author path preview starts from the first author waypoint of the current segment by default. To test the character starting from another position and then continuing through the author waypoints, click `地图点选` (Pick on Map) in the `NavMesh起点` (NavMesh Start) row of the sidebar and pick a point on the map in the same zone; once the point is picked, the previous editing tool is restored automatically. The cyan `S` serves only as the planning start of the current segment and is never written to or exported into the author `path`, so a single author waypoint can also be used to test "start to target" planning directly. With the `添加/选择` (Add/Select) or `框选` (Box Select) tool, `S` can be selected and dragged, and it can be removed with `Delete` or the toolbar's `删除` (Delete) button. Clicking an author waypoint or the planning start shows its action, coordinates, tier, target deck, and other details in the top-right corner of the map. With `自动展开` (Auto Expand) checked (the default), the current segment is planned automatically whenever a waypoint or the start changes, and `重新展开` (Re-expand) plans it immediately; in the result, the pink polyline shows the walking legs expanded by the runtime, and cyan directed edges show the selected zipline hops; expand `寻路诊断` (Pathfinding Diagnostics) in the `图层` (Layers) panel to show the `拓扑逐格路径` (Topology Cell Path), `几何紧绷折线` (Geometric Taut Polyline), `取直后折线` (Straightened Polyline), and `端点拼接与去冗` (Endpoint Splicing and Redundancy Removal) stages separately, while `最终计划路径` (Final Planned Path) in the same panel controls the final route. The diagnostics only cover the walking legs of the fully expanded, finally adopted plan, not failed global direct attempts or unselected walking baselines. On failure, the status bar names the failing author waypoint and shows the raw runtime reason, such as the start or end being off the mesh, the endpoints not being connected, the specified target deck being unreachable, or navmesh loading failing; if the start and end fall in two disconnected reachable regions, the map focuses automatically and connects the nearest boundary points on the two sides with a red dashed line, labeling the gap distance. Only when a precise gap cannot be obtained does it fall back to marking the whole failing leg; off-mesh endpoints still keep their amber distance markers.
- Quick test cleanup: actively switching to another editing tool, or to `断言` (Assert) / `日志分析` (Log Analysis), clears the temporary S/G and the planning result; switching to `禁区` (No-Go Zones) keeps both, and they show again back in `路径编辑` (Path Editing); holding `Alt` to pan temporarily does not count as leaving, and releasing it returns to the quick test.
- Live trajectory: during a test run, `实时实际路径` (Live Actual Path) keeps drawing MapLocator's real localization and the current position; a new test run clears the previous run's trajectory, and localization gaps are not filled with predicted points.
- Zipline toggle: `滑索规划` (Zipline Planning) in the sidebar decides whether preview and live test runs consider ziplines; checked sends `zip: true` and unchecked sends `zip: false`, and the full parameters are only copied when it is checked. When there is no zipline data or ziplines have no advantage, the author route is kept according to the runtime rules.
- Zipline pylon layer: `路径编辑` (Path Editing), `断言` (Assert), and `日志分析` (Log Analysis) share the `滑索架` (Zipline Pylons) toggle in `图层` (Layers). `路径编辑` and `断言` show the records of the current installation directory, while `日志分析` shows the zipline pylons in the current selection and in the ZIP snapshot of the same group; in all three 2D modes you can click a zipline pylon to see its basemap / world coordinates, navigation height, template, and Level, and they share the A / B selection, the center span, and the geometric connectivity check. The layer is independent of the route-level zipline toggle and does not change preview parameters, copied content, or live test runs; recorded candidates may be unpowered or already excluded by the runtime, and being geometrically connectable does not mean being actually usable.
- Multi-account ziplines: official-map imports derive a masked account identity from the `/map/mark/list` `roleId`; game runs derive the same identity from the UID captured during scene initialization; when zipline navigation starts without an account identity, navigation calls `CaptureUid` once first. Runtime planning filters by account before map. Legacy records without an account field are not attributed at import time: when zipline navigation runs, the current account claims them — if that account has no records of its own yet, the legacy coordinates are attributed to it wholesale and persisted in place, so nothing has to be imported again after an upgrade; if the account already has records of its own, nothing is claimed, so two sets of coordinates never mix and then silently go wrong after an account switch. A successful claim is announced to the user; see `ZiplineStore::claimLegacyRecords`. Offline route preview cannot read the in-game UID, so you can choose an imported masked account in the account drop-down next to `滑索规划` (Zipline Planning); it defaults to the most recently imported one and the choice is remembered in the browser. The choice also filters the current installation's zipline pylon layer, but is never copied into route parameters and never overrides the account detected during a live run. `日志分析` (Log Analysis) still filters snapshots by the account identity recorded in the matching run. Windows imports run in the cpp-algo embedded browser; on Linux, `agent/go-service/ziplineimport` captures the same endpoint through a local restricted MITM proxy, derives the account identity from the request URL's `roleId`, and stores records under `(account_id, map_id)` as well; an import that sees more than one `roleId` is rejected as a whole. The task's region option selects Skland (CN) or SKPORT (Global) and defaults to auto detection: Windows and macOS detect the region from the running game, while Linux does not support auto detection, so the region must be selected manually there or the task fails; SKPORT uses the same `zonai.skport.com` endpoint for Asia, America, and Europe, with `serverId` selecting the server. The MITM whitelist covers both `zonai.skland.com` and `zonai.skport.com`. Windows always clears the embedded browser site session before each import; Linux uses a throwaway Firefox profile on every import, so the session is never kept either.

Usually, the only fine-tuning you really need to do is:

1. Change key interaction points to `INTERACT`. An `INTERACT` point always runs, so `路径必经` (Required Waypoint) is not needed for it. When the prompt text has to be confirmed before pressing, add `interact_text` to that point after exporting — see [Async Interaction](#async-interaction-interact).
2. Change points that require jumping, sprinting, waiting for a teleport, or map transitions to the corresponding action.
3. Check whether the two points before and after an area transition fall in reasonable locations.

### Exporting

By default, what `复制路径` (Copy Path) copies to the clipboard is **only the `path` body**, not the complete node JSON, so it can be pasted directly into `custom_action_param.path`:

```json
"custom_action_param": {
    "path": [
        ...
    ]
}
```

The exported content is already in the canonical format that MapNavigator can directly consume; it is recommended to finish all changes on the page before copying.

With zipline planning enabled, the button changes to `复制完整参数` (Copy Full Parameters), and the copied result is `{ "path": [...], "zip": true }`, which can be used directly as `MapNavigateAction.custom_action_param`. When the imported route has route-level parameters such as `jump` or `heading_source`, preview, live test runs, and the copied full parameters all carry them; the heading of live test runs follows `试跑朝向` (Test Run Heading) on the page. The approach points, dismount points, walking points, and zipline-mount `INTERACT` points generated by the runtime are only for preview and are never mixed into the author configuration.

### Importing Project Nodes

Both `路径编辑` (Path Editing) and `断言` (Assert) use `选择项目节点` (Select Project Node) as their primary import entry. The tool scans the JSON / JSONC under the current project's `assets` and shows only the nodes that apply to the current mode:

- `路径编辑` (Path Editing): select a `MapNavigateAction` with a valid `custom_action_param.path` to load the full path for further editing; unless the node writes `zip: false`, the zipline toggle is checked as well;
- `断言` (Assert): selects `MapLocateAssertLocation` by default and loads its `zone_id` and `target` directly; after switching to `参考路线` (Reference Route), you can also select a `MapNavigateAction` to show its real path points on the assert basemap.

The selector searches by resource path, node name, or zone and shows each node's type, point count, and zone summary, so the wrong node is not picked automatically when a file contains several. When a navigation path lacks zone information, you still need to assign zones to its segments on the page; imports validate action semantics strictly — **an unknown action is rejected outright** and never silently downgraded.

Both modes provide a direct `读取剪贴板` (Read Clipboard) button. The tool automatically recognizes a complete Pipeline, a single `MapNavigateAction` / `MapLocateAssertLocation` node, a `{"path": [...]}` object, or a bare `path` array; when a navigation path lacks zone information, it still asks you to assign zones to its segments. Clipboard reading must be triggered by a button click, and the browser may ask for read permission the first time.

---

## `path` Data Format

This format is usually exported by the tool and does not need to be written by hand; refer to this section when you need to adjust it manually.

`path` is an array whose elements are listed in the order the author intends them to be executed. Which points a zipline can replace is covered in [Execution Order and `required`](#execution-order-and-required).

**Coordinates only**: continue to the next point upon arrival:

```json
[
    688,
    350
]
```

**Coordinates plus action**: perform that action once upon arrival:

```json
[
    720,
    350,
    "SPRINT"
]
```

**Explicitly declaring the coordinate tier** uses the object form instead; legacy arrays without a declaration are unaffected:

```json
{
    "action": "RUN",
    "target": [
        98.4,
        111
    ],
    "target_tier": "Wuling_L4_330"
}
```

`target_tier` and `ZONE` mean different things: the former only states which basemap the current `target` was clicked on, while the latter declares the context for route execution and area verification. Filling in `target_tier` on an ordinary point does not trigger a tier switch.

**An `INTERACT` point declaring its interact prompt text** likewise uses the object form; `interact_text` is the prompt text that point has to recognize:

```json
{
    "action": "INTERACT",
    "target": [
        331,
        1578
    ],
    "interact_text": "登记"
}
```

The array form `[x, y, "INTERACT"]` has no slot for these fields, so async interaction requires the object form; an `INTERACT` without `interact_text` keeps its original meaning (press the interact key once upon arrival). See [Async Interaction](#async-interaction-interact).

Only `INTERACT` points can take these fields — on any other action they are ignored, with one `carries interact fields without an INTERACT action` line in the log.

`NAVMESH` is an exception: it is a semantic pathfinding node and must use an object with `target`; it cannot be written as `[x, y, "NAVMESH"]`:

```json
{
    "action": "NAVMESH",
    "target": [
        1242.04,
        773.41
    ]
}
```

### Available Actions

| Action | Behavior on Arrival |
| ---------- | --------------------------------------------------------------------------------- |
| `RUN` | No extra action; continues to the next point. The default when the action is omitted |
| `SPRINT` | Sprints once |
| `JUMP` | Jumps once |
| `FIGHT` | Attacks once |
| `INTERACT` | Interacts once; with `interact_text` it becomes an async interaction instead, see [Async Interaction](#async-interaction-interact) |
| `COLLECT` | Collect: stops for OCR recognition and clicks to collect when a prompt shows up on the approach; a point with nothing collected on the way is walked onto and recognized once more, see [Collecting and Digging](#collecting-and-digging-collect--dig) |
| `DIG` | Dig: stops moving and triggers the digging subtask, see [Collecting and Digging](#collecting-and-digging-collect--dig) |
| `FIND` | Finds and approaches a target that exists only as a recognition box: turns the camera to search and walks toward the box; done once `find_stop` hits or the character gets near `find_arrive`, see [Finding and Approaching a Target](#finding-and-approaching-a-target-find) |
| `TRIGGER` | Route end point: recognizes `trigger_node` while walking; navigation succeeds on a hit or on reaching `target`, see [Ending on a Recognition Hit](#ending-on-a-recognition-hit-trigger) |
| `NAVMESH` | Plans a route automatically from the current localization and moves to `target`; must use the object form above |
| `TRANSFER` | Waits in place for an external force (story, teleport, etc.) to move the character to the next segment, then continues from the following points |
| `JUMP_PAD` | Jump pad: stands on the pad center, jumps when needed, steps and retries if it did not launch, then continues from the following points after landing; see [Jump Pads](#jump-pads-jump_pad) |
| `PORTAL` | Map transition point: after triggering, walks blind for a short distance and waits until localization reaches a map declared by a later `ZONE`; any other map keeps it waiting until the timeout |
| `HEADING` | Turns the camera to the specified orientation, then presses `W` once to make the orientation take effect |

### Execution Order and `required`

The navigator executes every point the author wrote in `path` order. Ordinary points and actions are all kept, and `NAVMESH` is expanded point by point too.

A zipline is a local replacement on the author route. During expansion the route is first split into segments at its boundaries; each segment is expanded along the author route as the walking baseline, and the planner compares "walk the baseline through this segment" with "walk to the boarding point → ride ziplines → walk from the dismount point to the segment end". Only when the zipline saves more than `min_gain` is the walking of that segment replaced as a whole; otherwise the segment is identical, point by point, to the route without ziplines.

The following nodes are segment boundaries; ziplines never cross them, and their actions are executed as usual:

- `ZONE`: declares the area context;
- every action point other than `RUN`, `NAVMESH`, and `JUMP_PAD`, such as `INTERACT`, `PORTAL`, `COLLECT`, `DIG`, `FIND`, `TRIGGER`, and `HEADING`;
- a `RUN` or `NAVMESH` point with `"required": true`.

When a segment contains a `JUMP_PAD`, it is first split at the pads into pieces; each piece is compared against ziplines by the rules above, and the pieces together form the baseline of the whole segment. A zipline chain that crosses the pads over the whole segment then replaces it only when it costs at least `min_gain` less than this baseline, and the pad is then skipped. When a zipline hop fails and the route is re-expanded, it starts after the pad if the player has already landed on the far side (not walkable to the point before the pad), and from the start of the segment if the player is still on the near side.

Only the `RUN`, `NAVMESH`, and `JUMP_PAD` points between two boundaries can be replaced by a zipline. When the route must pass a particular `RUN` or `NAVMESH` point, add `"required": true`. The array form has no slot for this field, so required points must use the object form:

```json
{
    "action": "NAVMESH",
    "target": [
        1001.89,
        305.68
    ],
    "required": true
}
```

Whether a route considers ziplines is set by `zip` in `custom_action_param`: leaving it out or writing `true` both consider them, and `false` makes the route walk the author route the whole way. When the user sets "Use ziplines when navigating" to "Always off", every route walks the whole way.

### Strict Arrival

Adding `true` at the end of the array means the point must be reached strictly:

```json
[
    700,
    350,
    "INTERACT",
    true
]
```

By default, the arrival check keeps a certain radius; once marked strict, the radius is smaller and arrival is slower, but the landing point is more precise. Actions such as interactions, jump platforms, teleports, and map transitions already use stricter arrival semantics on their own.

Strict arrival only controls arrival precision and does not make a point required. A strict-arrival `RUN` point can still be replaced by a zipline; use `required` when a point must be passed.

### Zone Declaration: `ZONE`

Use `ZONE` to specify the map area of the following points:

```json
{
    "action": "ZONE",
    "zone_id": "Wuling_Base"
}
```

This node produces no movement and only provides area **verification** context for the following path points. A `path` exported from a recording usually contains it already. Areas are compared by map: tiers and the basemap of the same map count as one area, so a tier name (such as `Wuling_L4_330`) in `zone_id` is equivalent to the basemap name (`Wuling_Base`).

### Adjusting Orientation: `HEADING`

Use `HEADING` to adjust the orientation on its own, without moving:

```json
{
    "action": "HEADING",
    "angle": 90
}
```

`HEADING` is always kept and does not need `required`. When a movement target precedes it, the navigator first reaches that target and then adjusts the orientation.

You can also give a coordinate to turn in the direction "current position → that coordinate":

```json
{
    "action": "HEADING",
    "target": [
        688,
        350
    ]
}
```

> [!NOTE]
>
> Point editing on the page covers path points with coordinates (`RUN / SPRINT / JUMP / FIGHT / INTERACT / PORTAL / TRANSFER / JUMP_PAD / COLLECT / DIG / FIND / TRIGGER / NAVMESH`): it can edit `required` and `target_tier` per point, choose `target_deck_y` for a single `NAVMESH` target, and derive `ZONE` declarations from area information: `ZONE` names the basemap zone of the map, and points whose coordinates are on a tier get `target_tier` on export. `HEADING` is a non-coordinate control node outside this editing model; it is recommended to add and maintain it manually after exporting the `path`. Likewise, the `find_target` / `find_text` / `find_stop` / `find_arrive` fields of `FIND` and the `trigger_node` of `TRIGGER` are written by hand after exporting — the tool only preserves them as they are.

---

## Node Parameters

The interface is an Action based on MAA `Custom`: `MapNavigateAction`.

`path` is the only required parameter; the other optional parameters go in `custom_action_param`:

| Parameter | Default | Description |
| ------------------ | ------- | -------------------------------------------------------------------- |
| `map_name` | Empty | Initial area context. Usually unnecessary when `path` already contains a `ZONE` declaration |
| `heading_source` | `"character"` | Heading source for navigation and zipline pylon aiming throughout the call: `"character"` uses the character heading, `"camera"` uses the camera heading; neither falls back to the other |
| `arrival_timeout` | `60000` | Maximum time allowed to reach a single point, in milliseconds; exceeding it counts as failure |
| `sprint_threshold` | `16.0` | Threshold for automatic sprinting, based on **the length of the continuously runnable segment ahead** rather than the straight-line distance to the current point |
| `enable_sprint` | `true` | Whether sprinting is allowed. Set it to `false` to disable sprinting for the entire navigation: automatic sprint never fires, and `SPRINT` points in the route are skipped |
| `interact_text` | Empty | Route-wide default for the interact prompt text, see [Async Interaction](#async-interaction-interact) |
| `interact_scan` | Empty | Route-wide default for the walking pre-filter node, see [Replacing the Icon Pre-filter](#replacing-the-icon-pre-filter) |
| `interact_rec` | `false` | Whether the route's `INTERACT` points recognize the prompt without pressing anything, see [Recognize Only, Never Press](#recognize-only-never-press-rec-mode) |
| `find_target` | Empty | Route-wide default for the `FIND` target recognition node, see [Finding and Approaching a Target](#finding-and-approaching-a-target-find) |
| `find_text` | Empty | Route-wide default for the `FIND` inline OCR text table; use either this or `find_target`, not both |
| `find_stop` | Empty | Route-wide default for the `FIND` prompt criterion; a hit counts as arrived |
| `find_arrive` | Empty | Route-wide default for the `FIND` arrival coordinate; getting near it counts as arrived |
| `enable_bootstrap_navmesh` | `true` | Whether to plan a navmesh leg at startup to join the route first. Set it to `false` to skip this step and walk the points recorded in `path` directly — the fallback for stacked terrain (platforms/catwalks/rooftops) where the startup plan detours badly |

Unknown top-level fields are silently ignored without errors.

Navigation requires both the position and the selected heading to be available; an unavailable heading is treated as a localization failure. Character-heading mode keeps the locator's occlusion protection: when the character arrow is not visible, the frame is rejected before position matching and the tracking state update, and localization is let through only after the occlusion has lasted 5000ms in a row. Camera-heading mode skips this arrow-occlusion gate but still validates the localization result, the camera heading, and the confidence. `MapLocateRecognition` and `MapLocateAssertLocation` keep the default occlusion protection.

In camera-heading mode, navigation hands the camera azimuth actually recognized on the previous tick to the locator as a **prior**, used for disambiguation when the model output has two peaks (for decoding details and the secondary-peak criteria, see [MapLocator](map-locator.md)). The prior is an observation, not a command, and is passed only when all of the following hold: the navigator is in the `Navigate` phase, this is not a global re-localization, and **no camera-turn command has been issued since the last successful position fix**. This is tracked with a monotonic **heading epoch**: any yaw command (steering, semantic `HEADING`, camera alignment, unstick turns, turning around after falling into water) and any phase switch increments the epoch, and a successful position fix records the epoch at that moment; only when the recorded epoch still equals the current epoch is that tick's heading used as the prior. Therefore the startup fix, global re-localization, the first tick after a phase switch, and ticks while turning carry no prior; the prior is also never derived from the target angle or from a turn amount that has not landed yet, and the value takes no part in position matching. It is not exposed to the Pipeline: passing it to `MapLocateRecognition` has no effect.

`interact_text` accepts a string or an array of strings, or `{ "node": "SomeOcrNode" }` to take the text table from that node (see [Sharing One Text Table Across Routes](#sharing-one-text-table-across-routes)); camelCase `interactText` is accepted as well. `interact_scan` accepts a string, camelCase `interactScan`. For both, the value written on a waypoint wins, and the route-wide value only fills in the `INTERACT` points that carry none of their own.

`interact_rec` is a boolean, camelCase `interactRec`, and it does not follow "the waypoint wins": writing `true` at the route level turns on all of the route's `INTERACT` points at once, and writing `false` on a point cannot turn it back off — a boolean cannot tell "written `false`" from "not written", so this field only ever switches points on. To keep a few points pressing as usual, leave it off the route level and write it point by point.

The interaction points of one route usually belong to the same business, in which case writing the value at the route level saves repeating it on every point:

```json
"custom_action_param": {
    "interact_text": ["登记", "接取委托"],
    "path": [
        ...
    ]
}
```

An empty string or an empty array for `interact_text` is rejected outright (the whole node parameter parse fails) rather than treated as absent: on the recognition side, empty text means "match anything", so the key would be pressed at any prompt. An empty string for `interact_scan` counts as absent and falls back to the shipped one.

`find_target` / `find_text` / `find_stop` / `find_arrive` accept camelCase (`findTarget` / `findText` / `findStop` / `findArrive`), and fields written on the point win. Route-wide defaults are filled by group: the **target source** (`find_target` / `find_text`) is filled as a whole — if a point sets either field, neither route-wide field applies to it; only when neither is set are both filled in. The **completion condition** (`find_stop` / `find_arrive`) is filled field by field, supplying only the fields the point does not set. Parameter parsing fails outright when a `FIND` point lacks a target source or a completion condition, or when the route level sets both `find_target` and `find_text` while the route contains a `FIND` point.

### Execution Result

`MapNavigateAction` is an Action node; it has no structured output like a Recognition, and there are only two results:

- The whole route is completed → success.
- Continuous lack of progress midway, or continuous deviation from the route until timeout → failure.

In a Pipeline, orchestrate it as an atomic action: **either the whole route is completed, or the node fails**.

### Complete Example

Paste the `path` exported by the recording tool into it and you have a complete node:

```json
{
    "DebugNavi": {
        "recognition": "DirectHit",
        "action": "Custom",
        "custom_action": "MapNavigateAction",
        "custom_action_param": {
            "arrival_timeout": 45000,
            "path": [
                {
                    "action": "ZONE",
                    "zone_id": "Wuling_Base"
                },
                [
                    405,
                    1592
                ],
                [
                    400,
                    1583
                ],
                [
                    380,
                    1567,
                    "SPRINT"
                ],
                [
                    331,
                    1578,
                    "INTERACT",
                    true
                ]
            ]
        }
    }
}
```

> [!TIP]
>
> `MapNavigateAction` should come after a node that has confirmed the entry state: first confirm that the character is in the expected scene, area, and near the expected orientation, then start the whole navigation, which noticeably increases the success rate. The `MapLocateAssertLocation` node exported by the `断言` (Assert) mode is well suited as this entry check.

> [!WARNING]
>
> Adjacent path points should be reachable from one another in one continuous walk. The navigator cannot pass through models or understand business mechanisms; jump pads use `JUMP_PAD`, and segments such as map transitions, falls, and ascent mechanisms can be split into `PORTAL` / `TRANSFER` / business nodes as an author-path fallback. Action points are always executed, except a `JUMP_PAD` that a zipline crosses over the whole segment; only `RUN` / `NAVMESH` points that must be passed need `required`.

---

## How `NAVMESH` Pathfinding Works

This section is for readers who need to understand the internal implementation; it can be skipped for everyday use.

1. Load the navigation data of the current region from `assets/resource/model/map/navmesh/`. Valley IV `map01`, Wuling `map02` and the dungeons `dungeon` each have four files: terrain `<region>.mesh.nav.gz`, pathfinding `<region>.grid.nav.gz`, mechanisms `<region>.mech.nav.gz` and occluders `<region>.occluder.gz`, each region read once the first time it is needed.
2. Infer the BaseNav zone based on the current localization area.
3. When ziplines are enabled, read the masked account identity captured during this run's initialization and load only that account's zipline records; if the identity is unavailable, fall back to walking. Legacy records without an account field are claimed by the current account while that account still has no records of its own (see "Multi-account ziplines" above) and then take part in filtering exactly like account-scoped records.
4. Snap the landing point according to the current floor height, rasterize the triangle faces within the window into cells with height intervals, execute A\* on the cell graph, and then straighten the result under clearance constraints.
5. Expand the planning result into ordinary `RUN` waypoints, which are then handed over to the movement execution chain. When the target is unreachable, a separate blind-walk fallback takes over, and the route it walks does not come from the planner.

`NAVMESH` is always expanded point by point in author order. When ziplines are considered, the expansion further splits the path into intervals at the [path boundaries](#execution-order-and-required) and uses each interval's author-route expansion as the walking baseline; an interval is replaced only when the zipline route costs at least `min_gain` less than the baseline, and the walk after dismounting prefers the floor the baseline arrives on.

When pure walking to a `NAVMESH` point is not connected, the point is not judged unreachable right away: the planner keeps looking for a bridging route of "walk to the boarding point → several consecutive zipline hops → walk from the dismount point to that point". As long as the boarding and dismount ends connect to the walkable surfaces of the start and the end respectively, this continuous chain takes priority over the blind-walk fallback; when pure walking is itself possible, the comparison still uses the interval cost and the `min_gain` threshold, so the planner never detours unconditionally just to ride a few more ziplines.

When one hop of the continuous chain fails, the runtime discards the remaining hops of that chain, waits for localization to stabilize again and snap back onto the navmesh, then rejoins at the first actually reachable point of the remaining route. If there is no reachable point to rejoin at, this navigation fails explicitly instead of continuing with the old post-dismount path generated from the expected dismount point.

When landing at the end of the chain (walking follows this hop), before dismounting the navigator first aligns the heading with the first planned walking point of the dismount leg, that is, the direction to walk next. The dismount itself carries momentum along the heading at the moment of the key press: however far the heading is off, the momentum is off by the same amount. A tangential deviation (about 90 degrees) is the worst case — all of that momentum is sideways to the walking direction, carrying the character sideways off the line it has to walk; a deviation along the walking direction (including 180 degrees, moving entirely backwards) only adds or removes a straight stretch, which the walking itself corrects. This step only affects the heading — if the turn fails, localization cannot be read, or it times out, the dismount proceeds as usual and the route is not interrupted.

Floor snapping is worth calling out separately: on multi-floor maps, triangle faces from several floors are stacked at the same planar coordinate. Without distinguishing height, the start or end point may be snapped to the wrong floor, which shows up as the character clipping through walls or the path being unreachable. BaseNav bakes the floor height for each zone into the data pack and filters candidate faces by height band during planning, so the landing point in multi-floor areas is deterministic.

> [!NOTE]
>
> The path editor's planning preview directly calls the C++ route expansion logic used by `MapNavigateAction` and reads the same navigation data. The preview does not implement a separate routing algorithm in JavaScript; actual execution is still affected by localization, terrain, and in-game conditions, so the outer Pipeline still needs failure fallback.

### Rope lifts

The mechanism file `<region>.mech.nav.gz` contains the rope lifts whose two ends are both marked in the data as lowered from the start. Each one carries a bottom and a top foothold plus the seconds one ride takes (the rise divided by the lift speed, plus one second of animation). Rope lifts the player has to lower from the top first are left out: an account may never have opened them, and planning through one could mean finding out only at the bottom that it cannot be used.

Rope lifts are only ridden upwards; going down always jumps off a ledge. The planner tries them in two situations:

- The start and the end are on walkable surfaces that are not connected: when no ledge jump gets there, or the rope route is shorter than the route with the jump, the rope route is used;
- The start and the end are on the same connected surface: the ride time is converted into a distance at running speed, and the rope route is taken only when walking from the start to the bottom, riding, and walking from the top to the end is shorter than walking directly. A rope whose top is closer on foot from its bottom than the ride itself is never considered.

Rope lifts are hooked up only by the full expansion at the start of a route; local re-planning after drifting off the route mid-run does not use them. In the planned route the rope bottom becomes a strictly reached `INTERACT` point whose text comes from `MapNavigatorRopeUseText` in `MapNavigator/Interact.json`; when that node is missing or has no text, the full expansion uses no rope lifts. After the interaction is pressed, the navigator waits for the ride time, then for consecutive stable localizations, and continues from the top. When no interaction prompt shows up at the bottom (for example because this account has the rope raised), that rope is marked unusable for the rest of this navigation and the remaining route is expanded again from the current position. Each abandoned rope logs `Rope unavailable at the bottom; re-expanding the remaining route without it.`; log analysis shows it as `放弃升降索` (Rope lift abandoned).

### Bamboo rafts

The mechanism file contains the bamboo-raft legs between docks. Legs are directed; each one carries the footholds on the departure and arrival shores, where to board and where to step off, the seconds one crossing takes, and the cost of the crossing converted into a distance.

Whether a route considers rafts is set by `boat` in `custom_action_param`: leaving it out or writing `true` both consider them, and `false` keeps the route off rafts. The planner tries rafts in two situations, riding at most two legs in a row:

- The start and the end are on walkable surfaces that are not connected: when neither a ledge jump nor a rope lift gets there, or the raft route is shorter, the raft route is used;
- The start and the end are on the same connected surface: the raft route is taken only when walking from the start to the dock, the crossing cost, and walking from the far shore to the end add up to less than walking directly (rope lifts included).

Rafts are hooked up only by the full expansion; local re-planning does not use them. When the navigator needs to re-plan mid-run while a raft still lies ahead on the route, it expands the remaining route again from the current position, so the raft is kept. In the planned route the departure dock becomes an async `INTERACT` point with `interact_rec`, whose text comes from `MapNavigatorBoatCallText` in `MapNavigator/Boat.json`; when that node cannot be read, the navigation uses no rafts. Docks often show other interaction rows next to the call prompt, so on recognizing `呼叫竹筏` (Call Raft) while approaching, the navigator only stops and does not press the interact key; the raft flow then clicks that exact row to call the raft. When three reads at the dock still do not recognize the prompt, a dock with a small trigger area first steps a little along the pier toward the raft and checks again, calling the raft as usual if the prompt now shows up; when it is still not recognized, the raft is taken to be moored already. After that the navigator follows the on-screen prompts, whose text and icon also come from `MapNavigator/Boat.json`: it walks along the pier onto the raft, stops to confirm once the scan spots the depart prompt and clicks it once confirmed, and after the raft has docked on the far side walks ashore and carries on. When any step before departure does not go through (for example the call prompt stays on screen after the click, the raft cannot be reached, or the depart prompt never appears), that raft is marked unusable for the rest of this navigation and the remaining route is expanded again from the current position; a crossing that times out or a failed step ashore after departure fails the navigation.

### Lifters

The mechanism file contains the lifters whose floors are all open and all have a door, with any number of floors; every pair of floors gets directed records each way (a "ride" below). Every side of a floor that has an open door and enough walkable surface outside counts as a door, and a ride gets one record for each pairing of a departure door with an arrival foothold; the planner picks them in ascending order of the straight-line distances from the start to the departure stand, from the stand to the door and from the foothold to the goal, plus the ride's cost. Departing from the top floor needs no button: the player walks straight towards the box centre, stepping onto the platform when it waits on the top floor and otherwise falling onto the platform parked below. Departing from any other floor needs an unlocked call button on that floor; rides without one are left out. Rides are also left out when the departure floor has no walkable surface outside the door connected to the button, or the arrival floor has no foothold outside the box on its open side; departing from the lowest floor additionally needs a walkable surface inside the platform box that the door path reaches. Each ride carries the departure stand (the stand next to the button when there is one, the door when departing from the top floor), the door path from the stand into the departure platform box, the departure and arrival box centres, the foothold outside the box on the arrival floor's open side, the names of both floors, and the seconds needed to call the platform and to ride across. A ride is costed for the slowest case: calling assumes the platform waits on the floor farthest from the departure floor (no call when departing from the top floor), riding goes by the height between the two floors, and both plus 4 seconds of actions are converted into a running distance, plus the few steps along the door path and off the platform.

Whether a route considers lifters is set by `lifter` in `custom_action_param`: leaving it out or writing `true` both consider them, and `false` keeps the route off lifters. Lifters are ridden both up and down, but a drop is preferred over a ride: when the route being compared against contains a drop, downward rides are not tried. The planner tries them in two situations:

- The start and the end are on walkable surfaces that are not connected: when neither a ledge jump nor a rope lift gets there, or the lifter route is shorter, the lifter route is used;
- The start and the end are on the same connected surface: the lifter route is taken only when walking from the start to the departure stand, the ride cost, and walking from the arrival foothold to the end add up to less than walking directly (rope lifts included).

Lifters are hooked up only by the full expansion; local re-planning does not use them. When the navigator needs to re-plan mid-run while a lifter still lies ahead on the route, it expands the remaining route again from the current position, so the lifter is kept. In the planned route the departure stand becomes one point: with a button it is an async `INTERACT` point whose text comes from `MapNavigatorLifterCallText` in `MapNavigator/Lifter.json`, and when that node cannot be read, the navigation uses no lifters; departing from the top floor it is a plain point, and on arrival the flow below starts without calling. After that, waiting at the door goes by time alone, and every other step waits for an on-screen prompt and uses time only as an upper bound; those prompt texts also come from `MapNavigator/Lifter.json`:

1. With a button, the navigator stops as soon as `呼叫` (Call) shows up while approaching it and presses the interaction key, which means the platform is not on this floor, then walks to the departure door and waits at least the calling seconds plus 1 second from the press before entering the box. When `呼叫` still does not show once it reaches the button, the platform is already on this floor and the navigator boards right away.
1. It walks along the door path into the platform box and stops as soon as the arrival floor's name shows up (`MapNavigatorLifterFloorText`; the floor-name tables are the `MapNavigatorLifterFloor*Text` nodes in the same file), then clicks that row and the platform starts. The platform lists only the other floors, so seeing the departure floor's name instead means the player fell down the shaft onto a platform that already waits on the arrival floor, and the navigator steps off right away. When neither name shows after 1 second at the box centre, the platform is not on this floor: a ride departing from the top floor is abandoned; otherwise, if it has not called yet it walks back to the button to call; if it has, it waits until the calling seconds plus 6 seconds have passed since the call.
1. After 65% of the expected ride it starts reading the row; the departure floor's name means the platform has arrived and stopped. When nothing shows within the expected time plus 5 seconds, a still-visible arrival floor name means the platform never moved; otherwise the ride counts as arrived.
1. It walks from the box centre to the arrival foothold and carries on with the rest of the route.

When any step does not go through (for example `呼叫` stays on screen after the click, the platform never comes, the floor name never shows, or stepping off does not reach the foothold), that lifter is marked unusable for the rest of this navigation and the remaining route is expanded again from the current position (after a black screen mid-walk it first waits for a fresh fix), with the start pinned to the floor the player is on: the arrival floor once the platform has arrived, the departure floor otherwise; after walking in on a ride from the top floor the player may already have fallen down the shaft, so no floor is pinned then. The leg after a completed ride also starts on the arrival floor, and the pin is dropped once the player is 6 pixels away from where they stopped. Each abandoned lifter logs `Lifter ride abandoned; handing off to replan without this lifter.`, or `Recovery timed out approaching a lifter button; dropping this lifter and replanning.` when obstacle recovery runs out on the way to the button; log analysis shows both as `放弃升降梯` (Lifter abandoned).

### Jump pads

The mechanism file contains the jump pads that are switched on, are not free jumps, and have a fixed landing given by the level data; pads with no walkable surface on the pad or near the landing are left out. Each one carries the pad centre, the stand on the pad and the landing; its cost is 5 seconds (stepping on, launching, flying and settling after the landing) converted into a running distance.

Whether a route considers jump pads is set by `jump_pad` in `custom_action_param`: leaving it out or writing `true` both consider them, and `false` keeps the route off jump pads. The planner tries them in two situations:

- The start and the end are on walkable surfaces that are not connected: when neither a ledge jump, a rope lift, a raft nor a lifter gets there, or the jump pad route is shorter, the jump pad route is used;
- The start and the end are on the same connected surface: the jump pad route is taken only when walking from the start to the pad, the 5-second cost, and walking from the landing to the end add up to less than walking directly. Pads whose landing is no farther to walk to from the pad than those 5 seconds are not considered.

Only one jump pad is used at a time: the legs walking to the pad and leaving the landing hook up no further jump pads, rope lifts, rafts or lifters, while ledge jumps still apply. Pads whose landing is less than 4 pixels from the pad centre horizontally are not used either: the jump pad action detects the launch once the player is 3 pixels from the centre, so a landing that close cannot be told from not launching.

Jump pads are hooked up only by the full expansion; local re-planning does not use them. When the navigator needs to re-plan mid-run while a planned jump pad still lies ahead on the route, it expands the remaining route again from the current position. In the planned route the pad centre becomes a `JUMP_PAD` point followed by the landing point; standing on it, jumping and detecting the launch work as in [Jump Pads `JUMP_PAD`](#jump-pads-jump_pad). Settling after the landing counts as reaching the landing point, and the route carries on from there. When the player cannot stand on the centre (`jump_pad_not_reached`), jumps without launching (`jump_pad_not_launched`), or obstacle recovery runs out on the way to the pad, that pad is marked unusable for the rest of this navigation and the remaining route is expanded again from the current position; not settling after the launch (`jump_pad_landing_timeout`) still fails the navigation. `JUMP_PAD` points written by authors are unaffected and still return false on failure. Each abandoned pad logs `Jump pad abandoned; handing off to replan without this pad.`, or `Recovery timed out approaching a planned jump pad; dropping this pad and replanning.` when obstacle recovery runs out on the way to the pad; log analysis shows both as `放弃跳台` (Jump pad abandoned).

### Running jumps

An optional section of the mechanism file holds jump links between ledges, paired with the game's jump parameters (gravity, maximum jump height, and horizontal speed at takeoff and in the air) with margins: the landing counts as 0.5 m higher than measured, the takeoff height is the lowest ground along the run-up and on both sides, and the clearance above the run-up, between the ledges and for 1 m past the landing is swept with the player 0.8 m off the takeoff line plus the body radius. Links still out of reach with these margins, that save little over walking around (less than 8 m), or whose swept band hits colliders are left out. Each link carries the takeoff ledge, the landing ledge, the foothold and the range where a takeoff works; links where the narrower side of the takeoff line offers less than 0.8 m of standing room or the takeoff range is shorter than 1 m are not used. Air walls are not among the colliders, so jump links cannot see them.

Whether a route considers running jumps is set by `jump` in `custom_action_param`: leaving it out or writing `true` both consider them, and `false` keeps the route off running jumps, point-for-point identical to having no such feature. A running jump costs the straight distance from the run-up start to the foothold plus 20 m, so where walking gets through, each jump has to save at least 20 m to be taken. Each leg is first planned with running jumps, and that result is taken directly when it uses no jump (when planning passed through jump links but the final route has no jump, the leg is planned again on foot); when it does jump or fails to get through, the leg is planned again on foot, and the jumping result is taken only when its total cost is lower than walking (or walking cannot get through at all); otherwise the leg stays point-for-point identical to having running jumps off.

There are two tiers: the run tier when run speed reaches, and the sprint tier when only a sprint reaches. The run-up starts at the press point (the sprint tier adds the short stretch for tapping sprint), and the route may turn into it from any direction: in game, running reaches full speed in about 0.13 s, turning is near instant and the player can still steer in the air, so no straight run-up is needed before takeoff. About 1.5 seconds of distance before the run-up start both tiers stop auto sprint: the run tier also cancels sprinting and presses jump at its lead point; the sprint tier keeps any ongoing sprint, pressing jump at the sprint lead point if still sprinting, or tapping sprint once a little earlier and pressing jump 100 ms later if it has dropped back to run speed. The jump takes over once the player is within the press lead plus about 0.6 seconds of running from the takeoff ledge, without first reaching the run-up start: the player aims at a point on the takeoff line about 0.6 seconds of running ahead, so drifting off the line gets pulled back, without braking or switching to walking. The press time is extrapolated at the current tier's speed from the current fix's age plus 60 ms of input delay, and the distance left to the takeoff ledge is the straight distance to the landing ledge minus the gap between the ledges, so a player off to one side of the takeoff line is timed by the distance actually jumped. The press point sits in the middle of the feasible takeoff window, and the stretch from the press point to the latest point a press still works, at the current tier's speed, is how late the press may come; that latest point lies at most 0.133 s of travel past the takeoff ledge, since a jump still works that long after leaving the ledge. From 400 ms before the press it is checked every tick: if the player is not running forward it waits for the next tick, and the jump is abandoned with a stop if the player is still sprinting in the run tier, has the dash it needs still cooling down, or is already later than that; when the player faces more than 45° off, the press waits and the player keeps turning as long as the next tick is still within that time, otherwise the jump is abandoned with a stop; how far the player is off the takeoff line does not hold the press. Between the press and the landing check the player keeps to the takeoff direction, and not being past the landing ledge 1 second after the press counts as falling short.

Running jumps are hooked up only by the full expansion; local re-planning, the blind-walk fallback probes, and the legs to and from rope lifts, lifters, rafts and jump pads plan on foot. Local re-planning and the detour after getting stuck stop their target on the takeoff side of the next running jump. When local re-planning mid-run finds no way through while a running jump still lies ahead on the route, the remaining route is expanded again from the current position, so the jump is kept. After an abandoned or short jump the remaining route is expanded again from the current position; after 2 jumps abandoned before takeoff, or 1 short jump, the rest of the route stops using running jumps. At run time the press logs `Running jump fired.`, the landing check logs `Running jump landed.` or `Running jump fell short of the landing rim.`, abandoning before takeoff logs `Running jump called off before takeoff.`, and handing off to re-expansion logs `Running jump failed; re-expanding the remaining route.`, which log analysis shows as `放弃跑跳` (Running jump abandoned).

### Lotus pads

An optional section of the mechanism file holds chains of lotus pads across the water in Wuling: from a takeoff spot on one shore, pad by pad, to the other shore, with every hop within reach of the game's jump parameters. Each chain carries the centre, radius and height of every pad on the way and marks the pads that sink once stepped on. Pads right next to the shore that could be walked onto are part of the chain too, so the player jumps from the shore itself and lands on the shore opposite. Only fixed pads and pads that sink are included; pads that move on their own or rise and fall with the water level are left out.

Whether a route considers lotus pads is also set by `jump` in `custom_action_param`; `false` keeps the route off them. Chains are used only when walking cannot get through, where they are compared by cost with rope lifts, rafts, lifters, jump pads and running jumps. A chain costs the horizontal length of its hops plus 2 m per hop and 20 m for the chain. Routes that can be walked do not change because of lotus pads. A goal more than 2 m away from any walkable surface is not reached over lotus pads, and the blind-walk fallback is dropped when its straight line crosses a lotus pad; both report the goal as unreachable. The bed of the water can lie underneath the edge of a shore, so when planning from the shore fails, the other walkable layers within about 1.3 m of the start are tried.

In the planned route the takeoff spot is a `JUMP_PAD` point followed by the foothold on the far shore. The takeoff spot is only 1 m from the water, so the navigator releases forward with about 3.3 m of the route left and enters the `WaitLotus` phase.

While sliding to a stop it turns the camera towards the first pad and measures the latency along the way, meaning the time from sending an input to seeing its result in a screenshot: it turns 20° first, takes screenshots in a row to see how long the picture takes to finish the turn, then turns the rest. If that gives no result within 1.5 seconds, 0.3 seconds is assumed. Every later look at the screen is pushed back by this much, so a hop is never planned from a picture taken before the last takeoff or halfway through a turn; inputs sent by time, such as jumping and releasing forward, are not affected by latency. Latencies of up to 0.3 seconds are supported; above that, sinking pads leave too little time to look at the screen.

Once at rest it takes a screenshot to see where the player stands. When the first pad is within reach without a run-up, or the remaining corners all lie within 1 m of the straight line to that pad, the player runs straight there and jumps, with the remaining distance used as the run-up; otherwise the player first walks to the farthest corner that can be reached in a straight line, comes to rest and looks again. The direction and duration of that walk are both fixed while standing still, so no amount of latency makes the player overshoot; if the player still cannot take off after 8 such walks, the crossing is abandoned.

The same steps repeat on every pad: 0.2 seconds plus the measured latency after landing, read the position and camera heading from a screenshot (located positions in Wuling sit about 0.57 m too far west, which is added back first), turn towards the centre of the next pad, run up to the edge and jump, and hold forward in the air for as long as the remaining distance needs, releasing early so the player lands near the centre; the turn towards the pad after that is sent while still in the air. The run-up is timed from the moment the stick is fully pushed. A jump pressed less than 0.4 seconds after landing may be ignored, so every takeoff waits at least that long. Turns of up to 45° are made during the run-up without checking another screenshot. A sinking pad starts to affect the takeoff about 1.2 seconds after it is stepped on, so the takeoff there is due within 0.8 seconds and the run-up is shortened when time runs out.

Landing on another pad of the chain continues from there. After falling into the water the navigator waits for the respawn and continues when the respawn spot is on the chain; otherwise the remaining route is expanded again from the current position. The same happens after more than 2 missed landings, 40 looks on one pad without lining up, or 4 seconds without recognising the pad underfoot. The first abandoned crossing is retried as it was; from the second one on, the pad that could not be reached is marked unavailable, and 3 abandoned crossings in one navigation fail it (`lotus_unavailable`). When the player falls into the water after a finished crossing, the remaining route is expanded again from the current position once back on shore; if the new route crosses lotus pads again, this counts towards the same 3, and reaching 3 or failing to expand the route fails the navigation (`river_fall_after_lotus`).

At run time the start and the end log `Lotus crossing started.` and `Lotus crossing finished.`, a measured latency logs `Lotus view lag measured.` (`view_lag_s` is the latency in seconds), a failed measurement logs `Lotus view lag not measured; assuming a slow machine.`, each stretch walked along the shore logs `Lotus shore step.`, each takeoff logs `Lotus hop.`, and each landing logs `Lotus footing.`. Abandoning logs `Lotus crossing abandoned; handing off to replan.`, and a recovery timeout on the way to the takeoff spot logs `Recovery timed out approaching a lotus takeoff; replanning.`; log analysis shows both as `放弃跳荷叶` (Lotus crossing abandoned). Falling into the water after a finished crossing logs `Fell into the water after a lotus crossing; re-expanding the remaining route.`, shown as `跳过荷叶后掉水` (Fell into the water after a lotus crossing).

---

## Collecting and Digging `COLLECT` / `DIG`

`COLLECT` and `DIG` are MapNavigator's built-in collection/digging semantic points. In `path`, write the corresponding action as the third element of the collection coordinate; at the moments listed below, the navigator automatically stops, synchronously triggers the corresponding Pipeline subtask, and continues to the next segment once it finishes, **without leaving navigation (`RunNavigation`) throughout**:

```json
"path": [
    { "action": "ZONE", "zone_id": "Wuling_Base" },
    [707, 838],
    [720, 832],
    [741, 802, "COLLECT"],
    [744, 800, "COLLECT"],
    [739, 792, "COLLECT"]
]
```

- `[x, y, "COLLECT"]`: As soon as an interaction prompt shows up on the approach, the navigator stops, triggers OCR recognition + automatic click collection (`AutoCollectClickStart`), and walks on. When it enters the arrival band and nothing has been collected for this point on the way, it keeps walking onto the point and stops there to recognize once more; if it cannot get there within a few seconds, it recognizes where it stands. So `COLLECT` points do not need `strict`.
- `[x, y, "DIG"]`: Triggers unconditional click digging (`AutoCollectDigStart`) upon reaching this point.
- Any number of `COLLECT` and `DIG` points can be mixed within the same `MapNavigateAction` node.
- **No need** to write `anchor` on the node or point `next` to `AutoCollectClickStart`.

In the tool: walk up to the collectible normally while recording, then change that point's action to `COLLECT` or `DIG` after stopping the recording.

Compared with the old `anchor` chain-splitting form, this approach needs no re-establishing of the connection, re-bootstrapping, or resetting of the sprint start grace period for each collection; the entire segment near collection points automatically disables sprinting, preventing overshooting the target; and multiple collection points are merged into a single Pipeline node, without needing to split them into multiple `GotoFindN` nodes.

### Related Files

| File | Responsibility | When Changes Are Needed |
| --- | --- | --- |
| `assets/resource/pipeline/AutoCollect/<region>/<route id>.json` | Path definitions, containing `MapNavigateAction` nodes and collection coordinates | Add new routes, adjust coordinates, add/remove collection points |
| `tools/AutoCollectRoute/routes.json` | Route registry: the region and collectibles of each route, the stock areas `stock_areas` of rare routes, plus the default target inventory of rare collectibles | Add new routes, adjust default target inventory |
| `assets/resource/pipeline/AutoCollect/Dispatch.json` | Target inventory pre-check and per-collectible route dispatch, generated from the registry | Never edit by hand; regenerate after changing the registry |
| `assets/resource/pipeline/AutoCollect/AutoCollectInventory.json` | Depot sync for the target inventory mode and the fallback when the sync fails | Adjust the inventory sync flow |
| `assets/resource/pipeline/AutoCollect/AutoCollectClick.json` | OCR and click subtask triggered by `COLLECT`, entry point is `AutoCollectClickStart` | Add or delete OCR-recognized collection object names |
| `assets/resource/pipeline/AutoCollect/AutoCollectDig.json` | Digging subtask triggered by `DIG`, entry point is `AutoCollectDigStart` | When digging interaction logic changes |
| `assets/resource/pipeline/AutoCollect.json` | Schedule, failure collection, and backpack storage before/after the task | Adjust the overall flow |

**In most cases, path authors only need to modify route files and the registry.**

In the target inventory mode, once the depot sync finishes, `AutoCollectInventoryPreflight` checks each selected collectible first and disables the dispatch node of every collectible that has reached its target. `AutoCollectLoop` then enters the dispatch nodes that are still enabled in order, and each runs the `__AutoCollect<route id>Run` nodes of its routes in order; a route covering several collectibles runs only once per pass. The `Run` node uses the generic `FailureCollectorRunTask` to execute the route; if any node inside the route fails, the Action records that route's `__AutoCollect<route id>Failed` Pipeline node and returns success so Pipeline continues with the next route. After all routes and the final backpack storage step finish, `AutoCollectFinish` calls those nodes in failure order to output the localized `$task.AutoCollect.route.*.failed`, then makes the Auto Collect task return failure.

### Parts Path Authors Do Not Need to Touch

The following files are maintained by cpp-algo developers; path authors do not need to modify them:

- `agent/cpp-algo/source/MapNavigator/navi_domain_types.h`: `ActionType` enum, `COLLECT`/`DIG` declared here.
- `agent/cpp-algo/source/MapNavigator/navi_config.h`: Subtask entry names, `pipeline_override`, wait time after collection, and other constants.
- `agent/cpp-algo/source/MapNavigator/semantic/semantic_nodes.cpp`: Execution logic after arriving at the collection point.

### Notes

**The old writing method is deprecated.** The old `anchor: { "AutoCollectClickAfter": "..." }` + `next: ["AutoCollectClickStart"]` chain-splitting writing method should no longer appear in new routes.

**`AutoCollectClickEnd`'s `next` must not be changed.** It points to `[Anchor]AutoCollectClickAfter` to maintain compatibility with old anchor chain calls. When called from a `MaaContextRunTask` subtask, cpp-algo temporarily nullifies this `next` via `pipeline_override`, allowing the subtask to exit cleanly. Changing it affects other routes still using the old writing method.

**Sprint control is runtime-managed.** For the entire segment before every `COLLECT`, `DIG`, and strict arrival point, automatic sprinting is hard-disabled by cpp-algo at the navigation state machine (`state_machine/`) level; path authors cannot and do not need to control it.

### Adding a Collection Route

1. Create `<route id>.json` under `assets/resource/pipeline/AutoCollect/<region>/`, referencing existing routes to write the basic skeleton of three nodes: `Start` → `Goto` → `End`, with node names starting with `AutoCollect<route id>`. The route id concatenates the region, the PascalCase English names of all its collectibles in the order of `items` in `routes.json`, and a sequence number that increments within the same prefix: the second Cosmagaric route in Wuling is `WulingCosmagaric2`, and a route collecting both Bloodcap and Wulingstone is `WulingBloodcapWulingstone1`.
2. Record the path with the tool, change the action of the collection target points to `COLLECT` or `DIG`, copy the `path`, and paste it into the `custom_action_param.path` of the `Goto` node.
3. Register the route's `id`, `region`, and `items` in `tools/AutoCollectRoute/routes.json`; rare routes must also declare `stock_areas` (the route builder fills it automatically, see the [stock check notes](../../../../tools/AutoCollectRoute/README.md#稀有采集物区存量检查)). Then run `uv run autocollect-route generate` to generate the dispatch nodes, task options, and texts in all five languages.
4. No changes are needed to `AutoCollectClick.json`, `AutoCollectDig.json`, or any cpp-algo source files.

---

## Async Interaction `INTERACT`

### Concept

`INTERACT` carries two meanings, decided by whether the waypoint has `interact_text`:

- **Without it**: when the point is selected for execution, press the interact key once upon arrival. This is the original point-action meaning.
- **With it**: when the point is selected for execution, it becomes an **async interaction**. On the last stretch toward that point, a background pre-filter watches for the interact prompt; when the prompt shows up the navigator stops and hands over to a Pipeline subtask, which OCRs the prompt and presses the interact key only when the text matches `interact_text`. The prompt showing up is the game's own confirmation that the character is in range, so that press completes the point — the little distance left is not walked.

The reason the route has to supply the text: there are far too many kinds of interactable, and the prompt wording differs per business, so no single shared table can enumerate them. Collectible names are a shared table, which is why `COLLECT` keeps its text in the Pipeline node; interact text has to be injected by whichever route uses it.

What a route may customize is those two recognitions — when to stop, and whether this is the one — plus whether a match presses anything:

| Field | Replaces | Left out |
| --------------- | ----------------------------------------------------------- | ----------------------------------------------- |
| `interact_scan` | The icon pre-filter that decides **when to stop** while walking | The shipped one, looking for the default icon |
| `interact_text` | The OCR text that decides **whether this is it** once stopped | The point is not async; it interacts on arrival |
| `interact_rec` | Whether a match **presses anything** | It presses |

What gets pressed is not customizable — it is always the interact key (F on Windows, a key code on macOS, a tap on the recognized prompt on touch controllers). To keep navigation from pressing at all, set `interact_rec`, see [Recognize Only, Never Press](#recognize-only-never-press-rec-mode). Everything past the UI the interaction opens belongs to the outer Pipeline; navigation returns once the point is done. See [Replacing the Icon Pre-filter](#replacing-the-icon-pre-filter).

### Writing Method

In `path`, write the interaction point in the object form and add `interact_text`:

```json
"path": [
    { "action": "ZONE", "zone_id": "Wuling_Base" },
    [405, 1592],
    { "action": "INTERACT", "target": [331, 1578], "interact_text": "登记", "required": true }
]
```

- `interact_text` accepts a string or an array of strings; any one of them matching is enough to press.
- When several routes recognize the same set of text, write `interact_text` as `{ "node": "..." }` to name an OCR node instead, see [Sharing One Text Table Across Routes](#sharing-one-text-table-across-routes).
- The text is matched against the OCR result as a **regular expression**, the same semantics as Pipeline's `expected`. Copy the in-game wording as-is; escape regex metacharacters yourself if the wording contains any.
- When a whole route belongs to one business, put `interact_text` at the top level of `custom_action_param` as the default, see [Node Parameters](#node-parameters).
- When navigation should only walk there and recognize the prompt, leaving the press to the outer Pipeline, add `interact_rec`, see [Recognize Only, Never Press](#recognize-only-never-press-rec-mode).
- A single route may mix interaction points from several businesses, and mix them with `COLLECT` / `DIG`, in any number.
- **No trailing `true` is needed**: `INTERACT` is already handled with strict arrival semantics.
- `INTERACT` is a boundary that ziplines never cross, so the interaction always happens and `required: true` makes no difference. See [Execution Order and `required`](#execution-order-and-required).

In the GUI: walk up to the interactable normally while recording, change that point's action to `INTERACT` after stopping, then add `interact_text` to it by hand after exporting the `path` (the editor has no input for it, but keeps it when the path is imported again).

### Writing Text That Survives OCR

OCR is not always reliable, which is why this field is **a set of** regular expressions rather than one literal line. List every variant:

```json
{
    "action": "INTERACT",
    "target": [331, 1578],
    "interact_text": [
        "^登记$", // anchored short verb, so other words in the ROI cannot latch on
        "^登記$", // traditional
        "(?i)^Register$", // (?i) ignores case
        "(?i)^Sign\\s*In$" // \\s* absorbs spaces OCR splits in
    ]
}
```

Rules of thumb:

- **Anchor first.** Matching is "contains", not whole-string equality, so for a short verb prompt like `登记` (Register) write `^登记$`; an unanchored `登记` matches any text in the same ROI that contains those characters.
- **Prefer too narrow over too wide.** A miss only wastes one visit to the point (navigation does not fail, see below), whereas a false match presses the key at the wrong thing.
- **List variants one per line instead of expecting one pattern to cover every language.** Write simplified, traditional, English and Japanese separately; the syntax is Perl-flavoured, so inline flags such as `(?i)` are available. Remember that a backslash is doubled in JSON.
- **Leading and trailing spaces need no handling** — the recognized text is trimmed before matching; `\\s*` is only for spaces split into the middle of the text.
- **JSONC comments work.** Note which language or which UI each line covers, and keep the reason when a line is disabled.
- **A malformed regex does not fail silently.** The injected text is validity-checked first, and an invalid pattern makes the whole subtask refuse to dispatch, logging `regex invalid`, `failed to override_pipeline` and `Prompt subtask failed to dispatch` in sequence; the point simply does not press, and navigation still does not fail.
- A ready-made model is `AutoPickInteractive` in `assets/resource/pipeline/RealTimeTask/AutoPick.json`: it mixes item names with verbs like `^采集$` and `^打开$` in one table, and records why a few lines are left out.

Reuse boundary: within one route a shared table goes at the top level of `custom_action_param` (see [Node Parameters](#node-parameters)); to share a table across routes, put it in an OCR node, see the next section.

### Sharing One Text Table Across Routes

When several routes recognize the same set of prompt text (most commonly one business spread over several areas), write `interact_text` as an object naming an OCR node, and the table only has to live in that one place:

```json
"path": [
    { "action": "INTERACT", "target": [331, 1578], "interact_text": { "node": "MyBusinessInteractText" }, "required": true }
]
```

When the whole route shares it, it can likewise go at the top level:

```json
"custom_action_param": {
    "interact_text": { "node": "MyBusinessInteractText" },
    "path": [
        ...
    ]
}
```

The named node is just an ordinary OCR node, with the text written in its `expected`; such a node often exists already (the recognition node of the button to be clicked after stopping), in which case no new node is needed at all:

```json
"MyBusinessInteractText": {
    "recognition": {
        "type": "OCR",
        "param": {
            "roi": "MyBusinessInteractButton",
            "expected": ["^登记$", "^登記$", "(?i)^Register$"]
        }
    }
}
```

Some boundaries:

- **Only `expected` is read; the node itself is never dispatched.** Its `roi` and other fields belong to whoever actually runs it; navigation neither reads nor changes them.
- **It must be an OCR node, and `expected` must be a non-empty array without empty strings.** Otherwise the log carries one `Interact text node must recognize by OCR` or `has no usable expected list` line, the point falls back to the plain meaning (press the interact key once upon arrival), and **the route still runs**.
- **A malformed object is a hard error.** A misspelled key, or a `node` that is not a string or is an empty string, makes the whole node parameter parse fail — the same failure as an empty `interact_text` string.
- **A value written on the point overrides the top level**, the same rule as for literal text; text and a node never coexist on one point, because they are the same field.
- **The node is read before the run starts**; on success the log carries one `Interact text resolved from node` line.

### Replacing the Icon Pre-filter

On the last stretch toward an interaction point, a background pass looks for the prompt icon at a fixed cadence and stops only on a hit. This step only decides whether stopping is worth it — after the stop, `interact_text` has to confirm before anything is pressed — so it can afford to be loose.

The shipped one is an ordinary Pipeline node, `MapNavigatorInteractScan`, with its `roi` / `template` / `threshold` written right there. When the prompt icon looks different, or does not appear in the default region, copy it, adjust it, and name it with `interact_scan`:

```json
"MyBusinessInteractScan": {
    "recognition": {
        "type": "TemplateMatch",
        "param": {
            "roi": [755, 330, 297, 312],
            "template": "MyBusiness/InteractHint.png",
            "threshold": 0.75
        }
    }
}
```

```json
{
    "action": "INTERACT",
    "target": [331, 1578],
    "interact_text": "登记",
    "interact_scan": "MyBusinessInteractScan",
    "required": true
}
```

- This node is **never dispatched**; MapNavigator only reads those three parameters out of it. It therefore needs no `action`, no `next`, and does not have to hang off any chain.
- `recognition.type` must be `TemplateMatch`. `template` may list one or more images, and any one matching stops the walk; when one prompt changes its icon with state (an Energy Alluvium's "Activate" versus "Claim / Abandon"), list them all. A single `threshold` applies to every image, or give one per image (defaulting to `0.75`). `roi` must be absolute coordinates in the 1280×720 base frame — the offset-from-previous-node form is not supported, since the pre-filter runs independently per frame and has no "previous node".
- `template` resolves as a path under `image/`, the same as anywhere else in the Pipeline, and a platform overlay's same-named image wins as usual — so swapping the image for touch backends only means adding one under `resource_adb`.
- If any of the above does not hold, the log carries one `Prompt scan node ...` line and **the points naming it fall back to "recognize once upon precise arrival"**. It does not take the route down with it and it does not silently press the wrong thing.
- At most 4 pre-filters are armed per route (one background thread each). One node named by several points counts once. Anything beyond that reports `Prompt scan node dropped at the cap`, and those points fall back to arrival recognition too.
- **A pre-filter needs `interact_text` alongside it.** A point naming only `interact_scan` falls back to the plain meaning (press the interact key on arrival) with the pre-filter inert, and logs one `names a prompt scan node without any interact text` line. The text may live on the point or be inherited from the route root.
- A loose threshold cannot stall navigation: one pre-filter hit completes the point, so a pre-filter that fires on anything only spends its own points one by one and the route still drains forward. Those points do not actually interact, though, so set the threshold from the icon itself.

### Recognize Only, Never Press: rec Mode

An `INTERACT` point carrying `"interact_rec": true` keeps the whole sequence — the pre-filter while walking, the stop when the prompt appears, the OCR confirmation once stopped — and **drops only the final key press**. The arrival radius stays tightened to the async-interaction value, and a prompt hit still completes the point.

When this is what you want: the prompt is up but which entry to take is the business's decision, while the interact key can only ever take the default one. The typical shape is one interactable carrying several rows (Claim / Abandon and the like) — the key always takes the first row, so the business's own "which row" switch never gets to matter. Let navigation just get there and recognize the prompt, hand the choice back to the outer Pipeline, and that switch is in charge again.

```json
{
    "action": "INTERACT",
    "target": [331, 1578],
    "interact_text": "领取",
    "interact_rec": true,
    "required": true
}
```

- **It needs `interact_text` alongside it**, for the same reason `interact_scan` does: a point whose text never resolved cannot enter the async path at all and falls back to the plain meaning (press the interact key on arrival), which is exactly what rec mode exists to avoid. To keep that degradation from pressing anyway, the plain path honours this field too — it skips the press and logs one `INTERACT in rec mode, skipping the key press` line.
- **The recognition after stopping still runs**; only the recognition node's own key action is swapped for `DoNothing`. So `interact_text` is authored exactly as before, and whether it matched still shows up in the log.
- **Navigation emits no click at all.** Whether the interaction happened is entirely the outer Pipeline's to validate — that was already async interaction's contract; rec mode just follows it through.
- When a whole route belongs to one business, `interact_rec` can go at the top level of `custom_action_param`, see [Node Parameters](#node-parameters) — bearing in mind it only ever switches points on.

### Arrival Determination and Movement

Async interaction points use the same set of values as collection points, all runtime-managed, with nothing for the path author to control:

- The arrival radius is tightened to a smaller value, relaxing back to the ordinary radius only when the point stays out of reach for a long time.
- Automatic sprint is disabled for the whole segment approaching such a point, preventing overshoot.
- The last stretch automatically switches from running to walking, so the character is less likely to run past the prompt's trigger range.

The pre-filter only runs **while that point is the one being walked to and the last stretch has been entered**, at a fixed cadence, and a tick where the background reported nothing costs nothing; a route with no async interaction points is therefore unaffected. Passing other interactables further away cannot be mistaken for this point's prompt.

### Fallback and Failure Semantics

- If the prompt never shows up on the way, **the authoritative recognition still runs once upon precise arrival** — a missed pre-filter does not skip the point. Every async interaction point therefore gets exactly one authoritative recognition: a hit on the way completes it, and otherwise arrival makes it up.
- **Async interaction never fails navigation.** The key press only happens when OCR matches the injected text, and never at all in rec mode; navigation itself does not verify that the interaction actually took place, and does not error out because no prompt was recognized. Whether the interaction succeeded has to be validated by the outer Pipeline (for example, the UI that should appear afterwards).

When the interaction opens a UI (a registration desk, a commission board), **make that point the last one of the route**: once the UI is up the character stops moving and the minimap is covered, so later points cannot be walked. This is the same author-side discipline as plain `INTERACT` without `interact_text` — async or not makes no difference here.

The `MapNavigatorInteract` node ships with a placeholder text that can never match, so a route that injects no `interact_text` recognizes nothing there and cannot press by mistake.

### Related Files

| File | Responsibility | When Changes Are Needed |
| ----------------------------------------------------- | -------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------ |
| The business's own route JSON | The `MapNavigateAction` node, interaction coordinates and `interact_text` | Add interaction points, change wording |
| `assets/resource/pipeline/MapNavigator/Interact.json` | Async interaction subtask, entry point `MapNavigatorInteractStart`, holds the prompt ROI and the key action; the shipped pre-filter `MapNavigatorInteractScan` lives here too | When the prompt region, the default interact key or the shipped pre-filter changes |
| `assets/tasks/setting/Keymap.json` | Interact key rebinding; `KeymapInteract` applies to this node as well | Add or remove nodes affected by rebinding |
| `assets/resource_macos/pipeline/MacOSKeyMap.json` | macOS key-code overrides, listed alongside the other interact-key nodes | Add or remove nodes that press the interact key |
| `assets/resource_adb/pipeline/MapNavigator/Interact.json` | On ADB / cloud / PlayCover, taps the recognized prompt box instead (a touchscreen has no F key) | When the touchscreen action changes |

**In most cases, path authors only need to modify their own route JSON.**

### Parts Path Authors Do Not Need to Touch

The following files are maintained by cpp-algo developers; path authors do not need to modify them:

- `agent/cpp-algo/source/MapNavigator/semantic/async_prompt_action.h` / `.cpp`: the shared implementation of prompt-driven actions, used by both `COLLECT` and async `INTERACT`.
- `agent/cpp-algo/source/MapNavigator/sensing/prompt_scan_profile.h` / `.cpp`: reading the pre-filter parameters out of a Pipeline node, and the validation chain around it.
- `agent/cpp-algo/source/MapNavigator/sensing/pipeline_node_reader.h` / `.cpp`: reading a Pipeline node's ROI, recognition type and interact text table.
- `agent/cpp-algo/source/MapNavigator/navi_config.h`: subtask node names, pre-filter cadence and last-resort constants, arrival values and others.
- `agent/cpp-algo/source/MapNavigator/navi_param_parser.cpp`: parsing of `interact_text` / `interact_scan` / `interact_rec` and propagation of the route-wide defaults, plus reading a named OCR node into a text table before the run starts.
- `agent/cpp-algo/source/MapNavigator/semantic/semantic_nodes.cpp`: the fallback execution logic upon arrival.

---

## Finding and Approaching a Target `FIND`

`FIND` handles targets that exist **only as a recognition box and have no coordinate**, such as NPC nameplates and prop labels. At runtime, the navigator steers the character by the recognition box, rotates the camera to search when the target is off screen, and completes the node once the configured completion condition is met.

Each `FIND` point is configured with two parameter groups: a **target source** (`find_target` or `find_text`; exactly one) and a **completion condition** (`find_stop` or `find_arrive`; at least one).

### Configuration

| Field | Type | Description |
| ---------------- | ------------------------------- | -------------------------------------------------------------------------------------------------------- |
| `find_target` | string | Node name of the target recognition. Any box-producing node may be used, e.g. `OCR`, `NeuralNetworkDetect`, `TemplateMatch`, or an `And` combo. Exactly one of `find_target` / `find_text`. |
| `find_text` | string \| string[] \| object | Inline OCR text table: a string or an array of strings. `{ "node": "SomeOcrNode" }` is also accepted, and is equivalent to writing that node name into `find_target`. Exactly one of `find_target` / `find_text`. |
| `find_stop` | string | Node name of the completion criterion; a hit completes the point. At least one of `find_stop` / `find_arrive`. |
| `find_arrive` | [number, number] | Completion coordinate `[x, y]`; entering its 2-unit radius completes the point (the same radius as strict arrival, `kStrictArrivalLookaheadRadius`). At least one of `find_stop` / `find_arrive`. |

Additional rules:

- All four fields accept camel case (`findTarget`, `findText`, `findStop`, `findArrive`).
- Node-level fields win; route-wide defaults are filled by group: the **target source** (`find_target` / `find_text`) is filled as a whole — a point carrying either field receives neither route-wide value, and only a point carrying neither receives both. The **completion condition** (`find_stop` / `find_arrive`) is filled field by field, supplying only the fields the point does not set.
- When both `find_stop` and `find_arrive` are configured, whichever is satisfied first completes the point.
- The following configurations fail during parameter parsing and never reach runtime: on a `FIND` point, both or neither of `find_target` / `find_text`; neither of `find_stop` / `find_arrive`; a `find_arrive` that is not an array of exactly two numbers; a route that sets both `find_target` and `find_text` while containing a `FIND` point.

> **Note**: `find_stop` must be able to distinguish the target from the background. `FIND` completes on a recognition hit alone and does not verify what the box points at; an overly broad criterion (for example, "an interact prompt on any character") completes the point early when other interactables pass by.

### Node Forms

- **With a coordinate**: when `target` is configured, the node first walks to that coordinate (the anchor) as an ordinary movement point, then starts the search.
- **Control node**: without `target`, the search starts as soon as the character reaches the point.
- The two forms differ only in where the search starts.
- The array form `[182.52, 173.4, "FIND"]` carries a coordinate only; the target source and completion condition must come from route-level defaults.
- `FIND` is an action point, so ziplines never cross it.

### Runtime Behavior

- **Target on screen**: corrects the heading by the box's horizontal offset and keeps walking. An offset within tolerance keeps the walk going; an offset beyond tolerance up to twice the tolerance is corrected while walking; an offset beyond twice the tolerance pauses the walk until the heading is aligned, after which the walk resumes.
- **Target passed**: when the box center drops below roughly two thirds of the screen height, the character is considered past the target; one short backward pulse is issued, followed by re-alignment.
- **Target off screen**: rotates the camera in fixed 30° steps. The search direction is the side on which the target was last seen and remains constant for the search; a target never seen uses a default side.
- **Target briefly lost**: after the target has been seen, 1-2 consecutive misses hold position; the search starts after three consecutive misses. A target never seen is searched for immediately, without waiting.
- **Completion checks while walking**: while the character is moving, `find_stop` is re-checked at fixed intervals within each walking cycle. When the criterion node resolves to a template (`TemplateMatch`; interact prompt icons usually do), a millisecond template pre-filter runs first, and a hit stops the walk for authoritative confirmation; a pre-filter false positive resumes the walk. When it does not (for example, an OCR node), the authoritative recognition runs directly at the same cadence.
- These cadences and thresholds are controlled by cpp-algo constants (`kFindSearchStepDeg`, `kFindMissGraceTicks`, `kFindAlignTolerancePx`, `kFindStopProbe*`, etc., in `navi_config.h`); route authors do not configure them.

### Completion and Failure

- **Completion**: `find_stop` hits, or the position enters the `find_arrive` radius (whichever is satisfied first); the node then completes and the flow advances to the next point.
- **Failure**:
    - a named node that does not exist, a recognition call that errors, or a hit without a valid recognition box (for example, using a `DirectHit` node as the target) fails the node immediately; this is not treated as "not recognized";
    - exhausting the budget (`kFindMaxSteps`, 48 ticks; or `kFindBudgetMs`, 60 seconds) without completion fails the node; `MapNavigateAction` returns false and the outer `on_error` or retry logic takes over.

### Relation to Adjacent Legs

The `FIND` search phase uses open-loop camera rotation and does not read the minimap (only the `find_arrive` distance test reads the locator). When the node ends, the character may stand outside the walkable mesh facing an arbitrary direction; the navigator resets this leg's steering and corridor bookkeeping on exit.

- Adding an ordinary movement point after a `FIND` point is recommended so that the next leg can re-localize;
- a `FIND` point as the final point of a route is also valid: the route finishes once it completes.

### Example

In the examples below, `GiftOperatorName` and `GiftOperatorApproachStop` are example node names; replace them with the recognition nodes of the business.

With a coordinate (walk to the anchor first, then search):

```json
{
    "action": "FIND",
    "target": [
        182.52,
        173.4
    ],
    "find_target": "GiftOperatorName",
    "find_stop": "GiftOperatorApproachStop"
}
```

Control node (search starts as soon as the point is reached):

```json
{
    "action": "FIND",
    "find_target": "GiftOperatorName",
    "find_stop": "GiftOperatorApproachStop"
}
```

### Related Files

| File | Responsibility | When Changes Are Needed |
| -------------------------------------------------- | ---------------------------------------------------------------------------------------------- | ------------------------------ |
| The business's own route JSON | The `MapNavigateAction` `path`, the `FIND` point and its `find_*` fields | Add a search point, change the target |
| The business's own recognition nodes | The nodes named by `find_target` / `find_stop` | The ROI or the text of the target or prompt changes |
| `assets/resource/pipeline/MapNavigator/Find.json` | The built-in OCR node `MapNavigatorFind` used for inline text; called per frame by the navigator and never dispatched on its own | The default ROI for inline text |
| `agent/cpp-algo/source/MapNavigator/semantic/find_action.cpp` | The search and approach implementation and the bookkeeping it clears on the way out | Maintained by cpp-algo developers, tuned against a live client |

---

## Ending on a Recognition Hit `TRIGGER`

`TRIGGER` goes at the end of a route and means "arrived once a certain screen shows up": a story sequence starting, a dialog or menu popping up, a prompt appearing.

The navigator recognizes `trigger_node` while it walks. On the first hit it stops, the whole navigation succeeds, and the outer Pipeline's `next` takes over. A hit counts wherever the character is, even halfway along the route. If nothing hits, reaching `target` completes the navigation.

### Usage

Replace `MyTaskTriggerNode` with your own recognition node:

```json
[
    {
        "action": "NAVMESH",
        "target": [
            182.52,
            173.4
        ]
    },
    {
        "action": "TRIGGER",
        "target": [
            182.52,
            173.4
        ],
        "trigger_node": "MyTaskTriggerNode"
    }
]
```

- `trigger_node` (or `triggerNode`) names a recognition node. Only its recognition runs; its action and `next` never execute.
- Use the object form and make it the last point of the route; anything else fails at parse time.
- `TRIGGER` walks straight to `target`. For pathfinding, put a `NAVMESH` point with the same coordinate in front of it as in the example; a hit during that leg counts too.

### Choosing the Node

- Recognition starts the moment navigation starts, so pick a screen that only appears at the destination. A dialog or prompt that also shows up elsewhere on the route ends the navigation there.
- Pick something that stays on screen for a while. Recognition runs every 300 ms and can miss a brief flash.
- Reaching `target` completes the navigation even if the screen never appears. Put `target` where the character should stop.

The hit screen often covers the minimap. The navigator loses its position then, but recognition keeps running and no unstick keys are pressed, so nothing disturbs the screen that just appeared.

### Failure

`MapNavigateAction` returns false when:

- `trigger_node` does not exist or its recognition errors (fails immediately);
- nothing hits and localization stays lost for more than 30 seconds.

### Related Files

| File | Responsibility | When Changes Are Needed |
| ----------------------------------------------------- | ----------------------------------------------- | ---------------------------------------------- |
| The business's own route JSON | The `MapNavigateAction` `path`, the `TRIGGER` point and its `trigger_node` | Add a trigger end point, change the node |
| The business's own recognition nodes | The node named by `trigger_node` | The ROI or the text of the hit screen changes |
| `agent/cpp-algo/source/MapNavigator/semantic/trigger_action.cpp` | Recognition on the way and completion on arrival | Maintained by cpp-algo developers |

---

## Jump Pads `JUMP_PAD`

There are two kinds of jump pads: ones that launch the character as soon as it steps on, and ones that need a jump while standing on them. Both are written as the same point, with `target` at the pad center; the navigator decides whether to jump:

```json
[
    {
        "action": "NAVMESH",
        "target": [
            1001.4,
            302.0
        ]
    },
    {
        "action": "JUMP_PAD",
        "target": [
            1001.89,
            305.68
        ]
    },
    [
        995.79,
        320.78
    ],
    {
        "action": "NAVMESH",
        "target": [
            1021.31,
            368.82
        ]
    }
]
```

### Runtime Behavior

1. Walks in and stops once inside the arrival band;
2. Waits until the character stands still. If it is more than 0.5 from the center, turns the camera toward the center and holds forward for a short step until it is within that range; a pad that launches on contact launches during such a step;
3. Still on the pad once within range, it jumps. If the character is still on the pad 1.2 seconds after the jump, that jump did not launch: the range tightens to 0.25, it steps again and jumps again;
4. Moving more than 3 from the center counts as launched; two consecutive unchanged fixes after that count as landed, and the route continues with the following points from the landing spot. The landing spot is set by the pad and does not depend on the facing at the jump.

When ziplines are considered, the pad is skipped if a zipline chain crossing it over the whole segment is cheaper; see [Execution Order and `required`](#execution-order-and-required). Pads with a fixed landing can also be left out of the route: the planner hooks them up itself when expanding `NAVMESH`, see [Jump pads](#jump-pads).

### Writing Tips

- `target` must be the pad center. A pad that needs a jump only reacts within about 0.8 of its center; off-center, the jump is just a regular jump in place.
- Stop the previous point 3–4 away from the pad on the walkable side. Pads often sit at cliff edges, so never place the approach point over the drop.
- Follow `JUMP_PAD` directly with the landing spot as a plain point, then continue with `NAVMESH` as usual. Each leg is planned from the point before it; without the landing point, the next leg would start from the pad side.

### Failure

`MapNavigateAction` returns false when:

| Reason | Meaning |
| -------------------------- | ------------------------------------------------------------ |
| `jump_pad_not_reached` | The step budget ran out before the character stood within range |
| `jump_pad_not_launched` | Three jumps did not launch, or no launch within 20 seconds of reaching the pad |
| `jump_pad_landing_timeout` | Did not stand still within 15 seconds after launch |

### Related Files

| File | Responsibility | When Changes Are Needed |
| ------------------------------------------------------ | -------------------------------------------- | --------------------------------- |
| The business's own route JSON | The `JUMP_PAD` point, its approach point and landing point | Add or adjust a jump pad segment |
| `agent/cpp-algo/source/MapNavigator/semantic/jump_pad_action.cpp` | Standing, jumping, launch and landing detection | Maintained by cpp-algo developers |

---

## Practical Tips

1. **Prefer `NAVMESH`; record only when semantics are needed.** For plain-movement routes, place the points by hand in the path editor, confirm them with planning, and copy; adjust a target the preview cannot reach on the spot instead of waiting for it to fail at runtime. Only routes with semantics such as interactions and map transitions need recording.
2. **Record rather than hand-write.** Walking through once in reality is usually more accurate than filling coordinates by feeling; if the precision of the recorded points is insufficient, move more slowly.
3. **Keep the starting state stable.** Before recording, tidy up the character's position and viewpoint, which significantly reduces later point correction.
4. **Keep special action points few and precise.** Add `INTERACT`, `JUMP_PAD`, `TRANSFER`, and `PORTAL` only where an interaction, a jump pad, or an area switch is needed. Action points are always executed, except a `JUMP_PAD` that a zipline crosses over the whole segment; only `RUN` / `NAVMESH` points that must be passed need `required`.
5. **Always check map transition points on cross-area routes.** Automatic addition of `PORTAL` is only a semantic annotation and does not mean every cross-area boundary is inherently reasonable.
