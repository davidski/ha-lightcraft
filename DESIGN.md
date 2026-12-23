# HA Lightcraft

## Purpose

A local Go TUI and web editor for designing, testing, and publishing holiday
and seasonal lighting sequences, schedules, and Home Assistant-controlled WLED
programs. Home Assistant remains the production source of truth. The designer
keeps local YAML working drafts and never adds designer entities or runtime
dependencies to HA. Those drafts may contain designer-only colors, which are
compiled into generated scripts.

## Decisions

- Language: Go; one small executable, fast startup, simple distribution.
- UI: Bubble Tea TUI plus a server-rendered local web editor. The web command
  uses Go's standard HTTP and template packages, binds to `127.0.0.1` by
  default, and requires an explicit `--listen` override for other interfaces.
  It renders each view directly from its final template, without rewriting
  rendered panels. It adds no browser-side framework or production runtime.
  When fronted by a
  reverse proxy, it accepts a validated `X-Forwarded-Prefix` while the proxy
  strips that prefix before forwarding; generated links and redirects retain
  the external path. Loopback hosts are always allowed, and exact public host
  names may be added with `WEB_ALLOWED_HOSTS`; arbitrary hostnames are
  rejected.
- Web presentation: the [Workbench design system](docs/design-system.md) defines the
  workbench layout: top navigation, quiet catalogs, an editor-local compact
  sequence preview, and grouped schedule fields. Presentation uses the same
  server-rendered draft and guarded mutation paths described below.
- HA access: direct REST/WebSocket state and validation APIs; native YAML
  publishing uses a separate file transport because YAML-defined HA entries
  are not editable through storage config endpoints. SSH is the production
  transport; local filesystem transport is used for tests. The container
  entrypoint creates a matching passwd/group identity for the configured
  `PUID`/`PGID` before dropping privileges so OpenSSH can run under arbitrary
  bind-mount ownership. REST supplies configuration validation and reload, not
  a second publishing implementation.
- Configuration: Home Assistant connection, package, and legacy migration
  settings come from environment variables; the designer working Bundle is
  projected to one native HA package file with top-level
  `automation`, `input_select`, and `script` keys. The color catalog
  (`<draft-root>/colors.yaml`) remains outside that package.
- Color catalog: `<draft-root>/colors.yaml` lives beside the draft snapshots,
  outside the `current` and `proposed` Home Assistant file trees.
- HA file ownership: one designer-owned native YAML package contains all three
  managed configuration kinds; unrelated Home Assistant entries remain in
  separate files.
- Dates: fixed windows only, either annual (`M-D`) or one-off (`YYYY-M-D`);
  there are no anchor-relative windows (e.g. "the week before Thanksgiving").
  Generated automations evaluate time in HA's timezone. Date ranges are inclusive.
  All-day assignments use the complete date window without daily start/stop
  times.
- Production schedules: HA automations/scripts. The designer generates and
  updates those entries; it does not run schedules itself.
- Assignment content: an assignment either runs a reusable color sequence
  against ordinary light targets, or activates a named WLED preset/playlist
  through an explicit HA light entity, select entity, and select option. WLED
  programs belong to assignments, never to color-sequence steps.
- Schedule layering: assignments, color and WLED, carry an integer `priority`
  (1–100, default 1, higher wins; 1 is stored as an omitted `priority`) so a short schedule such as Christmas can sit
  on top of a long one such as Winter on the same lights without splitting date
  ranges. The default schedule is the lowest tier, below every priority. A WLED
  assignment layers on its light and select entity like any other tier.
- WLED ownership: the WLED app owns effects, palettes, segments, speed,
  intensity, and preset/playlist definitions. The designer references those
  definitions through HA and does not call the WLED API or synchronize frames
  across devices.
- Import: pull the configured native HA package into `<data>/current` and keep
  the editable designer bundle as the package basename directly in
  `<data>/proposed`. For the default package, these are
  `data/current/ha_lightcraft.yaml` and `data/proposed/ha_lightcraft.yaml`;
  the configured `packages/` prefix is only the remote HA path. `--data DIR`
  selects the root; it defaults to `data`. Every entry in the designer-owned
  package is imported. Web startup also accepts an empty local workspace; its
  Publish view can run the same import flow, while publication remains disabled
  until an imported baseline exists.
- Migration: imports detect the legacy `holiday_lights` format and read its
  optional scene file transiently to convert it into color sequences. Scenes
  are never copied into `current` or saved as a modern draft file. Migration
  is supported by the CLI and web import flows. Imports then retire the
  legacy selector pieces (`script.holiday_lights`, `input_select.holiday`,
  and the `exterior_lights_activate` / `1665867675382` exterior on/off
  automations). Default lighting (for example, exterior warm white) is a
  Lightcraft default schedule, not an HA-owned automation. Imports
  also regenerate a missing assignment playback helper and the
  `lighting_assignments` controller when assignment players arrive without
  them; matching entries are left unchanged.
- Color representation: sequence steps store and publish Home Assistant
  `xy_color`; RGB is derived only for readable swatches and previews. Older
  RGB-only sequence data is converted when imported.

## Runtime flow

```text
HA package -> `<data>/current` -> `<data>/proposed` -> TUI/web edit -> native HA projection
                 ^                         ^
                 |                         |
                 +------ web Import -------+
                                                            |
                                                            v
                             publish diff -> stale check -> backup -> publish -> verify
                                                                              |
                                                                         rollback on error
```

The `color`, `sequence` and `schedule` subcommands (`cli_edit.go`) are a third
draft editor. They load `<data>/proposed` with `LoadDraftBundle`, mutate with the same
helpers as the web editor (`upsertColor`, `saveColorSequence`,
`saveLightingAssignment`, and the deletes),
then run `ValidateBundle` and `validateLighting` and save with
`SaveBundleAtWithReferences`, so a running web editor reloads the change from
disk. They write only the draft and never publish. A color delete is refused
while any sequence step carries its name (steps copy name and XY, so the catalog
holds no id link); a sequence delete is refused while a schedule uses it. Steps
take name and XY from the catalog, as the web form does. `schedule set` updates
an existing schedule field by field, so only changed flags are needed. The CLI
works offline: unlike the web form it neither resolves light groups nor checks
targets or WLED presets against the HA inventory, so targets must be `light.*`
entities. `schedule delete` removes the player and playback helper and
regenerates the controller (dropping it with the last schedule); publishing the
removal still needs `--delete` approval. Ids come from the positional `<id>` or
`--id`; without one, `set` derives it from `--name` and refuses to overwrite.

Ids become Home Assistant object ids, and HA rejects non-slugs (double or edge
underscores) only at config reload, after the publish. `colorID` therefore
collapses and trims underscores, and `entityName` (sequences, schedules, light
ids) and `colorSlug` (colors) validate saves against the same slug shape.
Existing ids are not re-validated on load, only on save.

`publish` is headless-safe: it never opens the TUI, and `--yes` skips the prompt.
Flags may precede the command (`--yes publish`); an unknown positional argument
is an error rather than silently launching the TUI.

`schedule delete <id>` and the web and TUI schedule deletes share one model
function, `deleteLightingAssignment`. It removes the schedule's player script and
playback helper, regenerates the `lighting_assignments` controller without it
(or drops the controller with the last schedule), and revalidates. A deleted
schedule reaches Home Assistant only through the normal publish removal
approval above (`removedRefs`), which deletes the script, helper, and updated
controller in one verified, rolled-back write; unpublished schedules just vanish
from the draft.

An empty local workspace is a valid web starting state; the web Home Assistant
view offers an import that refreshes both snapshots and merges colors from
Home Assistant into the local catalog, with imported values winning on matching
IDs while local-only colors remain. The web host guard allows loopback by default
and exact configured public hosts through `WEB_ALLOWED_HOSTS`, while rejecting
other hostnames. Import requires confirmation when replacing proposed native
HA files, but an empty proposed workspace can be initialized directly. The
current snapshot preserves the configured
HA package path for ordinary file diffs while local package drafts use the flat
layout described above. Web and
TUI edits write only to `<data>/proposed`;
`<data>/current` is the comparison baseline. The web editor keeps one
in-memory draft behind a mutex. Mutation requests use
a per-process token and expected bundle hash, so stale browser tabs cannot
silently overwrite newer changes. Draft files are updated when mutations are
submitted. The web and TUI share one inventory loader for Home Assistant states,
entity metadata, locations, and readiness/error reporting, with UI-specific
presentation of the results. They reuse the same schedule playback-control
and guarded publisher paths. Schedule editors select
targets from a native checkbox picker rather than accepting entity IDs as free
text. Web publishing is enabled only when an
imported baseline and HA credentials are configured, the local draft has no
external file changes, and the user types `PUBLISH`. It
delegates to the same stale-check, backup, validation, verification, and
rollback publisher as the TUI and CLI flows.

For a color-sequence assignment, the generated player obtains the sequence's
steps and cycles them against its light targets. For a WLED assignment, the
generated player turns on the configured WLED light, selects the configured
option on the configured HA select entity, and remains active so a preset or
playlist is not restarted on every controller check. The shared
`lighting_assignments` controller starts eligible players at Home Assistant
start, on its five-minute time pattern, and after automation reload; the same
eligibility check stops players outside their inclusive date/time window. A
scheduled start or stop can therefore take up to five minutes to take effect.
An all-day WLED assignment therefore supports a controller such as the floating
string running continuously during a holiday period while Hue assignments use
shorter nightly windows.

Stopping a player always follows the assignment's `off` or `leave` behavior.
Pause stops the player; resume lets the controller apply the normal date and
time rules again. WLED and color
assignments participate in the same resource-overlap checks, including a WLED
select entity, so two assignments cannot contend for the same managed resource.
The one exception is layering: two enabled assignments, color or WLED, that
share a light (or WLED select) and overlap in dates and hours are rejected only
when their priorities are equal (a `priority` field error); at different
priorities the higher one plays. A default assignment with a priority above 1
is rejected.

A default schedule (`fallback: true` in the assignment variables) is a
color-sequence assignment below every priority, and a draft may hold at most
one. It never conflicts with regular assignments. Unlike regular schedules,
whose groups are expanded to member lights on save so overlap checks compare
real lights (brightness-only members of a group are dropped on that expansion,
so a mixed group can still be a regular target and the default keeps driving
the dropped lights; a brightness-only light chosen directly is rejected, as is
a group with no color lights; both target pickers label each choice from the
same rule via `lightColorNote`), a default keeps its targets as entered: a group stays a group and
follows its membership in HA without republishing (its members are still
validated on save). A default may also target brightness-only lights (HA
applies the brightness and ignores the color), so a mixed group such as the
exterior lights can be the default. Its sequence may loop or play once.

Every color player is a `restart`-mode script that plays on the `lights` list
the controller passes and exits when that list is empty. Because Lightcraft
knows every assignment's lights and priority when it generates YAML, it fixes
the tiers then: an assignment's higher tiers are the assignments, color or
WLED, of greater priority that share one of its lights or its WLED select, and,
for the default, every regular assignment including WLED. The controller computes each color player's
lights at run time as its targets minus the lights of every higher-tier
assignment whose helper is not `idle`. HA group helpers are expanded. An
integration group that lists `group_entities` (such as Zigbee2MQTT) is addressed
as the group, for a single groupcast, while none of its members are owned;
otherwise only its unowned members are addressed. Paused counts as owned,
so a paused assignment keeps its lights dark. A WLED player cannot play part of
its light: while any higher-tier helper is not `idle` the controller stops it
and returns its helper to `idle` without turning the light off, so it owns
nothing and lower tiers see the light as the higher tier's; once every higher
tier is `idle` again the normal start (player `off`) restarts it and reselects
its option. Its `finish: off` turns the light off only when no higher tier owns
it and, unless paused, no lower tier sharing it is `running`.

The controller processes assignments highest tier first: all stops, then all
starts, then the default's stop or start, so each tier sees the ownership the
tiers above it just settled. It restarts a color player only when that player
is off or one of its higher-tier helpers has just left `idle` (the `claim`
trigger, a higher tier starting or pausing from idle) or returned to `idle`
(the `release` trigger). The restart recomputes the player's lights and
replays its sequence from the first step, so a higher tier starting takes its
lights from lower tiers and a higher tier stopping hands them back. The regular
five-minute check never restarts a running player, so it does not reapply a
schedule over manual changes. The controller is `queued` so the claims and
releases caused by its own helper changes run as follow-ups; a lower tier can
therefore drive a just-claimed light for the moment until that follow-up run.
At midnight it also returns paused helpers to `idle`.

A color player that stops with `finish: off` turns off only its current lights
(its targets minus higher-tier ownership), and of those, skips any a lower tier
whose helper is `running` targets (group members included), because that tier
takes them back on the release. A pause turns off all of its current lights,
since a paused assignment keeps owning them. Stopping highest tier first keeps
this correct when tiers stop together: a lower tier stopping in the same run
turns those lights off itself.
The off waits 2 seconds after the player stops, so a `turn_on` the player
already sent over Zigbee cannot land after it and leave a light on.

## Compatibility and ownership

Existing color-sequence assignments retain their data shape (`priority` is
omitted at the baseline 1; a stored 0 or missing value reads as 1). Loading a draft or importing from HA upgrades a regular color
player that still has the older fixed-target form to the dynamic player, so
drafts saved before priorities validate and republish without edits. WLED assignments are additive and require a valid `light.*` entity,
`select.*` entity, and currently available select option when HA inventory is
available. Legacy `holiday_lights` imports still convert color scenes
transiently; they do not create WLED programs or copy scenes into the modern
data tree. Native YAML import, diff, and publish continue to use the configured
HA package path and guarded publisher.

The web Home Assistant workspace leads with local publish status and a summary
of added, updated, or removed sequences and schedules. Typing PUBLISH approves
every removal in that diff; the TUI does too, plus any `--delete` refs, while
the `publish` CLI approves removals only through `--delete`. The web editor rechecks the on-disk draft and baseline on
every page load and form post and reloads them when a CLI import or publish
changed them. An item edit submitted from a stale page is applied to the
reloaded draft; import and publish instead return to the reloaded page for
review. Package changes appear
in an initially open, full-width disclosure only when present; generated YAML
is collapsed by default. Local status does not claim the live HA state is in
sync. Import is a separate lower section whose disclosure reveals the existing
replacement confirmation. There is no file picker or separate in-memory save
step: editor updates persist to the proposed draft immediately. A rejected
color, sequence, or schedule edit leaves the draft unchanged; the web server
keeps that one submission in memory and re-renders it on the same object with an
error notice so it can be corrected. Validation errors that belong to one form
field are wrapped as a `fieldError` naming that field, so the page also marks the
control invalid and shows the message beside it; the error text is unchanged for
the TUI and CLI. The local color
catalog remains outside that view and is edited through the Colors workspace.

Sequence previews are draft-only views. They take light targets from schedules
that reference the sequence and cycle each defined color step by its hold time;
they never call Home Assistant or change light state. WLED assignments are not
expanded into previews: their effects, palettes, segments, speed, intensity,
and preset/playlist definitions remain owned and previewed by the WLED app.

## Publish safety

1. Validate the draft at the trust boundary.
2. Re-import the entries recorded in the baseline and compare them with the
   pulled source snapshot.
3. Refuse publication if the live fingerprint differs from the imported
   baseline. The selected YAML draft carries a local sidecar fingerprint of
   the complete imported HA YAML set, so unrelated file changes also block.
4. Project both baseline and draft to native HA YAML, show that semantic diff,
   and publish the same projected data after confirmation.
5. Back up the imported state locally.
6. Update only changed or explicitly approved entries; never replace an entire
   HA category.
7. Reload the affected HA YAML domains, automations last: their reload runs
   the assignment controller, which must see the reloaded players and helpers.
8. Re-import and compare every affected entry.
9. Restore the exact pre-publish files and reload them if any update,
   validation, reload, or verification fails.
10. After success, re-pull live HA into the baseline directory as well as
    memory, so a restarted editor does not reload the pre-publish baseline and
    reject the next publish as stale.

The assignment trust boundary rejects mixed content modes, malformed HA entity
domains, and overlapping managed resources at equal priority. A color
player's start, refresh, and stop act only on the lights no active higher tier
owns; it never turns on or off a light that a running or paused higher-tier
assignment owns, and a `finish: off` release never turns off a light a running
lower tier takes back. Connected TUI/web authoring
requires successful Home Assistant state and entity-registry inventory before
saving WLED assignments; a registry failure blocks the save rather than
broadening choices or downgrading validation. It checks the selected WLED light,
select entity, and option against the current
HA inventory. WLED pickers use retained entity-registry metadata: only
`platform: wled` color-capable lights are offered, and only `preset` or
`playlist` selectors on the same non-empty device (with matching config entry
IDs when both are present) are offered. Native import, offline editing, and native publication validate
managed YAML shape but do not have HA state inventory; imported option
references are preserved and may become stale until revalidated in a connected
editor. The generated WLED action is limited to Home Assistant service calls
for the selected light and option; no direct WLED network access is part of the
publish path.
