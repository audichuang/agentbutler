# Fixed by the installed app

What every installed desktop app already knows: the updater's public key and feed
address (`updater.json`, in the shape of Tauri's configuration), the bundle
identifier and the icons.

The public key and the feed address are never changed: an app already installed
would refuse the next update.
