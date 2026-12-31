# Image sizes

Recommended pixel sizes for game art, taken from what the game ships
(surveyed 2026-10-10). When you replace a file, keep the size of the file you
replace unless a row below says otherwise. Placement, naming and frame rules
live in [content authoring](../docs/content-authoring.md) and the
`how_to_add_a_new_*.md` guides in the repository root.

## General rules

- In-world size comes from `graphics.size_classes` in `config.yaml`, not from
  the pixel size. Pixel size is about detail, not about how big the sprite looks.
- A horizontal strip whose width is four times its height (`w == 4*h`, for
  example 2048x512) plays as a 4-frame animation.
- Downscale a sheet once, as a whole, never frame by frame: per-frame resampling
  makes the cycle shimmer. Convert to premultiplied alpha before resizing and
  back after, or edges show a halo.
- Save PNGs with real compression (for example Pillow `optimize=True,
  compress_level=9`).
- Keep generated sources and work files outside the repository; ship only the
  runtime files.

## World

| Element | Folder | Size | Layout and notes |
| --- | --- | --- | --- |
| Monster, model silhouette | `sprites/mobs/` | 512x512 | Only a model without animation sheets (the ship turret) uses a standalone silhouette. Animated creatures use sheets and a separate [atlas portrait](../docs/atlas-miniatures.md). |
| Monster walk, attack, dying | `sprites/mobs/` | 1024x1024 | 2x2 grid of 512x512 frames; `_l`/`_r` = screen-left/right. A 2048x512 four-frame strip also works. One exception: `sakura_jorogumo` ships 2048x2048, frames of 1024x1024, for her fine linework and her size in the game. Every other monster, bosses included, keeps frames of 512x512. |
| NPC idle | `sprites/characters/npcs/` | 2048x512 | 4-frame strip, figures aligned by the feet. Static NPC: 512x512. |
| Prop, structure, plant | `sprites/environment/props`, `structures`, `nature` | 512x512 | Content planted flush on the frame bottom, about 20 px headroom. Tall plants 512x1024; large structures 1024x512 or 1024x1024. |
| Wall texture | `sprites/environment/walls/` | 256x256 | Tiling texture. |
| Wall-mounted decor | `sprites/environment/walls/` | as authored | Transparent cut-out; animated decor is a 2048x512 strip. |
| Floor texture | `sprites/floor/` | 64x64 or 128x128 | Use one size per variant group. All floor groups in Sakura Garden use 128x128, including the water variants. |
| Sky panorama | `sprites/sky/` | 2048x512 | `_day` / `_night` pairs; a few 1536x512 panoramas exist. |
| Buff effect | `sprites/interface/buffs/` | 2048x512 | 4-frame strip. |

## Interface

| Element | Folder | Size | Layout and notes |
| --- | --- | --- | --- |
| Item, weapon, armor, accessory, spell, trap, atlas and achievement icons | `sprites/interface/*` | 128x128 | Unframed art; the engine draws the frame (see `icon_frames.yaml`). Legacy 64x64 icons stay as they are. |
| Small glyph icons | `sprites/interface/icons/` | 24x24 | |
| HUD mode and domain icons | `sprites/interface/ui/` | 256x256 | `hud_mode_rt`/`hud_mode_tb` draw at 64x64, `hud_domain_<school>` at 48x48 (UI units, top right). Author on a black backing; `hud_icon_key.kage` keys it out at load. |
| Hero portraits | `sprites/characters/heroes/` | 64x64 and 256x256 | `<hero>.png` for the party card, `<hero>_full.png` for the full portrait. |
| Dialogue portrait | `sprites/interface/dialogue/` | 512 wide, 768 to 1024 tall | `dialogue_<npc>.png`, head to mid-chest on a painted background. The window shows the middle at 1:2; the sides are bleed. The moving parts are marked in `dialogue_portraits.yaml`. |
| Monster card art | `sprites/interface/cards/` | 1254x1254 | |
| Camp and theme backgrounds | `sprites/interface/camping/`, `theme/` | 1536x1024 | |
| Theme frames | `sprites/interface/theme/` | exact shipped size | The boot check rejects a frame of any other size (for example the 160x160 frames). |
| Panels | `sprites/interface/ui/` | shipped size of the panel | Each panel has its own size; keep the one you replace. |
| New decorative UI art | `sprites/interface/...` | about 4x its draw size | Measure the draw size in UI units; the largest interface scale is x4. Example: the merchant shop display draws at 164x109 and ships at 660x440, the frame corner draws at 64x64 and ships at 256x256. |
