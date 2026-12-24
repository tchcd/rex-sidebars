-- @NAME@: @TITLE@ for Rex. Written by `@NAME@ setup`; run that again after an
-- update instead of editing this file.
--
-- In init.lua:
--
--     require("@NAME@").setup{ key = "@KEY@" }
--
-- Options: key, both (a key for the two sidebars together), icons ("nerd" or
-- "plain"), editor, bin.

local M = {}

local options = {}

local function toggle(ctx, both)
  if not ctx.block_id then error("@NAME@: no pane has the focus", 0) end
  local command = { options.bin or "@BIN@", "toggle", "--block", ctx.block_id }
  if both then table.insert(command, "--both") end
  if options.icons then table.insert(command, "--icons=" .. options.icons) end
  if options.editor then table.insert(command, "--editor=" .. options.editor) end
  local result, err = rex.exec(command, { timeout = 20 })
  if not result then error("@NAME@: " .. tostring(err), 0) end
  if not result.ok then error(result.stderr, 0) end
end

rex.action{
  name = "@NAME@_toggle",
  title = "@TITLE@: Toggle",
  description = "Open or close the @LOWER@ beside this pane.",
  run = function(ctx) toggle(ctx, false) end,
}

function M.setup(chosen)
  options = chosen or {}
  if options.key then rex.bind(options.key, "@NAME@_toggle") end
  if options.both then
    rex.action{
      name = "@NAME@_toggle_both",
      title = "Files and Repo Sidebars: Toggle",
      description = "Open both sidebars beside this pane, or close those that are open.",
      run = function(ctx) toggle(ctx, true) end,
    }
    rex.bind(options.both, "@NAME@_toggle_both")
  end
end

return M
