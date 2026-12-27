// node server.mjs <folder>: the update server, which says how long a file is, as
// GitHub's does.
import { createReadStream, statSync } from "node:fs";
import { createServer } from "node:http";
import { join, normalize } from "node:path";

const root = process.argv[2];

createServer((req, res) => {
	const url = new URL(req.url, "http://127.0.0.1");
	const file = join(root, normalize(url.pathname));
	const info = statSync(file, { throwIfNoEntry: false });
	console.log(req.method, req.url, info ? info.size : 404);
	if (!info?.isFile()) return res.writeHead(404).end();
	res.setHeader("Content-Length", info.size);
	createReadStream(file).pipe(res);
}).listen(8421, "127.0.0.1");
