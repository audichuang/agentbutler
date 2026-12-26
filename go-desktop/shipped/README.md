# Fixed by the installed app

What every installed desktop app already knows, copied from
`crates/desktop/src-tauri/` of audichuang/aghub: the updater's public key and
feed address (`updater.json`, in the shape of `tauri.conf.json`), the bundle
identifier and the icons.

The public key and the feed address are never changed: an app already installed
would refuse the next update.
