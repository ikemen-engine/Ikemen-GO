// Store one game archive per deployment and overlay it at boot.
"use strict";
(() => {
	const DB_NAME = "ikemen-loader:" + new URL(".", location.href).pathname;
	const STORE = "zips";
	const KEY = "user-game";
	const MAX_BYTES = 500 * 1024 * 1024; // 500 MB cap

	// Folders that legitimately sit at the root of a content zip. A lone root
	// folder with one of these names is content, not a wrapper dir to strip.
	const CONTENT_ROOTS = new Set(["chars", "stages", "data", "font", "sound", "music", "save", "external", "modules", "video", "resources"]);

	// ---- IndexedDB (single record, replaced on each install) ---------------
	function idbOpen() {
		return new Promise((resolve, reject) => {
			const req = indexedDB.open(DB_NAME, 1);
			req.onupgradeneeded = () => req.result.createObjectStore(STORE);
			req.onsuccess = () => resolve(req.result);
			req.onerror = () => reject(req.error);
		});
	}
	async function idbReq(mode, fn) {
		const db = await idbOpen();
		try {
			return await new Promise((resolve, reject) => {
				const tx = db.transaction(STORE, mode);
				const req = fn(tx.objectStore(STORE));
				tx.oncomplete = () => resolve(req.result);
				tx.onerror = () => reject(tx.error || new Error("IndexedDB transaction failed"));
				tx.onabort = () => reject(tx.error || new Error("IndexedDB transaction aborted"));
			});
		} finally {
			db.close();
		}
	}
	const idbGet = () => idbReq("readonly", (s) => s.get(KEY));
	const idbPut = (rec) => idbReq("readwrite", (s) => s.put(rec, KEY));
	const idbClear = () => idbReq("readwrite", (s) => s.delete(KEY));

	// ---- memfs helpers (promisified Node-callback API from fs-shim) --------
	function fsCall(name, ...args) {
		return new Promise((resolve, reject) => {
			globalThis.fs[name](...args, (err, res) => err ? reject(err) : resolve(res));
		});
	}
	async function readFile(path) {
		const fd = await fsCall("open", path, 0, 0);
		try {
			const st = await fsCall("fstat", fd);
			const buf = new Uint8Array(st.size);
			let off = 0;
			while (off < st.size) {
				const n = await fsCall("read", fd, buf, off, st.size - off, off);
				if (n <= 0) break;
				off += n;
			}
			return buf.subarray(0, off);
		} finally {
			await fsCall("close", fd);
		}
	}
	async function writeFile(path, data) {
		// O_WRONLY | O_CREAT | O_TRUNC
		const fd = await fsCall("open", path, 1 | 64 | 512, 0o644);
		try {
			await fsCall("write", fd, data, 0, data.length, 0);
		} finally {
			await fsCall("close", fd);
		}
	}

	// ---- layout analysis ----------------------------------------------------
	function cleanName(n) {
		n = String(n).replace(/\\/g, "/").replace(/^(?:\.?\/)+/, "");
		if (!n || n.startsWith("__MACOSX/") || n.split("/").includes("..")) return "";
		const base = n.split("/").pop();
		if (base === ".DS_Store" || base === "Thumbs.db") return "";
		return n;
	}

	// prefix is the single wrapper folder ("MyGame/") to strip, or "".
	async function analyzeZip(zip, verify = false) {
		const files = [];
		for (const entry of zip.entries) {
			const name = cleanName(entry.name);
			if (name && !name.endsWith("/")) files.push({ name, entry });
		}
		if (!files.length) throw new Error("zip contains no usable files");

		// A README can sit next to a wrapper. A loose DEF belongs with its own subfolders.
		let prefix = "";
		const roots = new Set(files.filter((f) => f.name.includes("/")).map((f) => f.name.split("/")[0]));
		if (roots.size === 1 && !files.some((f) => /^[^/]+\.def$/i.test(f.name))) {
			const [root] = roots;
			if (!CONTENT_ROOTS.has(root.toLowerCase())) {
				prefix = root + "/";
				for (const f of files) {
					if (f.name.startsWith(prefix)) f.name = f.name.slice(prefix.length);
				}
			}
		}

		const hasSelect = files.some((f) => /^data\/(?:.+\/)?select\.def$/i.test(f.name));
		const charDefs = new Map();
		const charLines = [];
		const stageLines = [];
		const looseChars = [];
		const looseStages = [];
		const decoder = new TextDecoder();
		for (const { name, entry } of files) {
			const def = !hasSelect && /\.def$/i.test(name);
			// On install check every payload before replacing the current game.
			if (!verify && !def) continue;
			const data = await zip.readEntry(entry);
			if (!def) continue;

			// A stage can include an attached character with its own DEF, AIR and states.
			const text = decoder.decode(data);
			const parts = name.split("/");
			const root = parts[0].toLowerCase();
			if (/^\s*\[\s*(?:[\w-]+\.)?(?:stageinfo|bgdef|camera)\s*\]/im.test(text)) {
				if (parts.length === 1) looseStages.push(name);
				else if (root === "stages") stageLines.push(name);
				continue;
			}
			// Intro and ending storyboards often sit beside the character DEF.
			if (!/^\s*\[\s*(?:[\w-]+\.)?files\s*\]/im.test(text)) continue;
			if (parts.length === 1) {
				looseChars.push(name);
			} else if (root === "chars") {
				if (parts.length === 2) {
					charLines.push(parts[1]);
					continue;
				}
				const dir = parts.slice(1, -1).join("/");
				const own = parts.at(-1).toLowerCase() === parts.at(-2).toLowerCase() + ".def";
				// Prefer the DEF named after its folder, including in grouped rosters.
				const key = dir.toLowerCase();
				if (own || !charDefs.has(key)) charDefs.set(key, own ? dir : dir + "/" + parts.at(-1));
			}
		}
		for (const [dir, line] of charDefs) {
			// Ignore definitions in a character's own subfolders.
			const parents = dir.split("/");
			parents.pop();
			while (parents.length && !charDefs.has(parents.join("/"))) parents.pop();
			if (!parents.length) charLines.push(line);
		}

		let mapTo = "";
		if (!hasSelect && !charLines.length && !stageLines.length) {
			if (looseStages.length) {
				mapTo = "stages/";
				stageLines.push(...looseStages.map((d) => "stages/" + d));
			} else if (looseChars.length && files.some((f) => /\.(sff|air)$/i.test(f.name))) {
				const rawName = prefix ? prefix.slice(0, -1) : looseChars[0].slice(0, -4);
				const dir = rawName.replace(/[^\w .-]+/g, "_").trim() || "customchar";
				mapTo = "chars/" + dir + "/";
				const own = looseChars.some((d) => d.toLowerCase() === dir.toLowerCase() + ".def");
				charLines.push(own ? dir : dir + "/" + looseChars[0]);
			}
		}

		if (!mapTo && !files.some((f) => f.name.includes("/") && CONTENT_ROOTS.has(f.name.split("/")[0].toLowerCase()))) {
			throw new Error("no game folders, characters or stages found");
		}
		return { prefix, mapTo, hasSelect, charLines, stageLines, fileCount: files.length };
	}

	// ---- select.def merge ---------------------------------------------------
	// Insert into the original bytes so legacy encodings and comments survive the edit.
	async function appendToSection(data, section, newLines) {
		if (!newLines.length) return data;
		const root = section === "Characters" ? "chars/" : "stages/";
		async function entryKey(name) {
			name = name.replace(/\\/g, "/").replace(/\/$/, "");
			const preferFolder = section === "Characters" && !name.includes("/");
			if (name.toLowerCase().startsWith(root)) name = name.slice(root.length);
			if (/\.(def|zip)$/i.test(name)) return name.toLowerCase();

			// Match resolveCharDef and resolveStageDef when a slot omits the extension.
			const file = name + ".def";
			const folder = name + "/" + name.split("/").at(-1) + ".def";
			const [first, fallback] = preferFolder ? [folder, file] : [file, folder];
			const stat = await fsCall("stat", "/ikemen/" + root + first).catch(() => null);
			return (stat?.isFile() ? first : fallback).toLowerCase();
		}

		const CR = 13, LF = 10;
		const decoder = new TextDecoder();
		const existing = new Set();
		let pos = -1;
		let nl = "\n";
		for (let start = 0; start < data.length;) {
			let end = start;
			while (end < data.length && data[end] !== LF && data[end] !== CR) end++;
			const text = decoder.decode(data.subarray(start, end)).split(";", 1)[0].trim();
			start = end;
			if (data[start] === CR) start++;
			if (data[start] === LF) start++;
			if (start > end) nl = decoder.decode(data.subarray(end, start));

			if (text.startsWith("[") && text.endsWith("]")) {
				if (pos >= 0) break;
				if (text.slice(1, -1).trim().toLowerCase() === section.toLowerCase()) pos = start;
			} else if (pos >= 0 && text) {
				pos = start;
				const line = text.replace(/^slot\s*\{/i, "").replace(/\}$/, "");
				const name = line.split(",", 1)[0].trim();
				if (name) existing.add(await entryKey(name));
			}
		}
		const add = [];
		for (const name of newLines) {
			const key = await entryKey(name);
			if (!existing.has(key)) add.push(name);
			existing.add(key);
		}
		if (!add.length) return data;
		if (pos < 0) {
			pos = data.length;
			add.unshift("", "[" + section + "]");
		}
		if (pos && data[pos - 1] !== LF && data[pos - 1] !== CR) add.unshift("");
		const result = new Blob([data.subarray(0, pos), add.join(nl) + nl, data.subarray(pos)]);
		return new Uint8Array(await result.arrayBuffer());
	}

	// Motifs can keep their own select.def alongside system.def.
	async function extendRosters(dir, info) {
		for (const name of await fsCall("readdir", dir)) {
			const path = dir + "/" + name;
			if ((await fsCall("stat", path)).isDirectory()) {
				await extendRosters(path, info);
			} else if (name.toLowerCase() === "select.def") {
				const data = await readFile(path);
				const chars = await appendToSection(data, "Characters", info.charLines);
				const merged = await appendToSection(chars, "ExtraStages", info.stageLines);
				if (merged !== data) await writeFile(path, merged);
			}
		}
	}

	// ---- boot-time overlay (called by main.js before go.run) ----------------
	async function applyStoredOverlay(setStatus, setProgress) {
		let rec = null;
		try {
			rec = await idbGet();
		} catch (e) {
			console.warn("loader: IndexedDB unavailable, skipping user game", e);
			return;
		}
		if (!rec || !rec.buf) return;
		try {
			resetEl.style.display = "inline";
			pillEl.textContent = "Load game… (current: " + rec.name + ")";
			const zip = openZip(new Uint8Array(rec.buf));
			const info = await analyzeZip(zip);
			if (setStatus) setStatus("Installing " + rec.name + " — " + info.fileCount + " files…");
			await mountZipBuffer(zip, "/ikemen", {
				mapName: (n) => {
					n = cleanName(n);
					if (!n) return null;
					if (info.prefix && n.startsWith(info.prefix)) n = n.slice(info.prefix.length);
					return n ? info.mapTo + n : null;
				},
				onProgress: (done, total) => {
					if (setProgress && total > 0) setProgress(done / total);
				},
			});
			if (!info.hasSelect && (info.charLines.length || info.stageLines.length)) {
				await extendRosters("/ikemen/data", info);
			}
			if (setProgress) setProgress(1);
			return zip.game;
		} catch (e) {
			// Extraction can already have changed the file tree. Only a fresh boot is safe.
			throw new Error("Could not load " + rec.name + ". Choose Reset to default game or load another ZIP. " + e.message);
		}
	}

	// ---- install / reset -----------------------------------------------------
	function fmtMB(n) { return (n / (1024 * 1024)).toFixed(1) + " MB"; }

	// A second drop or a reset must not race an install still checking its files.
	async function runAction(action, ...args) {
		if (ui.inert) return;
		ui.inert = true;
		if (await action(...args)) location.reload();
		else ui.inert = false;
	}

	async function installBlob(blob) {
		const name = (blob && blob.name) || "game.zip";
		try {
			if (!blob || typeof blob.arrayBuffer !== "function") throw new Error("not a file");
			if (blob.size > MAX_BYTES) {
				showStatus("\"" + name + "\" is " + fmtMB(blob.size) + " — the limit is 500 MB.");
				return false;
			}
			showStatus("Checking " + name + "…", true);
			const buf = await blob.arrayBuffer();
			const bytes = new Uint8Array(buf);
			if (bytes.length < 22 || bytes[0] !== 0x50 || bytes[1] !== 0x4b) {
				showStatus("\"" + name + "\" doesn't look like a zip file. Drop a .zip of MUGEN/Ikemen content.");
				return false;
			}
			const zip = openZip(bytes);
			const info = await analyzeZip(zip, true);
			await idbPut({ name, buf });
			showStatus("Installed " + name + " (" + info.fileCount + " files) — restarting…", true);
			await new Promise((resolve) => setTimeout(resolve, 600));
			return true;
		} catch (e) {
			console.error("loader: install failed", e);
			showStatus("Couldn't install \"" + name + "\": " + (e && e.message ? e.message : e));
			return false;
		}
	}

	async function reset() {
		showStatus("Removing custom game — restarting…", true);
		try {
			await idbClear();
		} catch (e) {
			showStatus("Could not remove the installed game. Check browser storage permissions.");
			return false;
		}
		return true;
	}

	// ---- UI -------------------------------------------------------------------
	// Keep the picker above the touch controls when visible.
	const style = document.createElement("style");
	style.textContent = [
		"#loader-ui { position: fixed; right: 12px; bottom: 26px; z-index: 50;",
		"  display: flex; flex-direction: column; align-items: flex-end; gap: 6px;",
		"  font: 12px/1.4 system-ui, sans-serif; }",
		"#loader-ui.hidden { display: none; }",
		"#loader-status { color: #999; max-width: min(60vw, 340px); text-align: right; }",
		"#loader-status:empty { display: none; }",
		"#loader-pill { background: #181818; color: #ddd; border: 1px solid #333;",
		"  border-radius: 999px; padding: 6px 14px; cursor: pointer;",
		"  font: 12px/1.2 system-ui, sans-serif; }",
		"#loader-pill:hover { border-color: #e33; color: #fff; }",
		"#loader-reset { color: #777; text-decoration: underline; cursor: pointer; display: none; }",
		"#loader-reset:hover { color: #f66; }",
		"#loader-update { color: #777; text-decoration: underline; cursor: pointer; }",
		"#loader-update:hover { color: #fff; }",
		"#loader-drop { position: fixed; inset: 0; z-index: 60; display: none;",
		"  align-items: center; justify-content: center;",
		"  background: rgba(0, 0, 0, 0.72); pointer-events: none; }",
		"#loader-drop.active { display: flex; }",
		"#loader-drop > div { color: #fff; font: 20px/1.4 system-ui, sans-serif;",
		"  border: 3px dashed #e33; border-radius: 12px; padding: 40px 60px;",
		"  background: rgba(24, 8, 8, 0.6); }",
	].join("\n");
	document.head.appendChild(style);

	const ui = document.createElement("div");
	ui.id = "loader-ui";
	document.body.appendChild(ui);
	const statusEl = document.createElement("div");
	statusEl.id = "loader-status";
	const pillEl = document.createElement("button");
	pillEl.id = "loader-pill";
	pillEl.type = "button";
	pillEl.textContent = "Load game…";
	pillEl.title = "Install a zip of MUGEN/Ikemen content (Shift+F8)";
	const resetEl = document.createElement("a");
	resetEl.id = "loader-reset";
	resetEl.textContent = "Reset to default game";
	const updateEl = document.createElement("a");
	updateEl.id = "loader-update";
	updateEl.textContent = "Check for updates";
	updateEl.title = "Re-download the latest game files, bypassing the browser cache";
	ui.append(statusEl, pillEl, resetEl, updateEl);

	const dropEl = document.createElement("div");
	dropEl.id = "loader-drop";
	const dropMsg = document.createElement("div");
	dropMsg.textContent = "Drop game zip to install";
	dropEl.appendChild(dropMsg);
	document.body.appendChild(dropEl);

	const inputEl = document.createElement("input");
	inputEl.type = "file";
	inputEl.accept = ".zip,application/zip";
	inputEl.style.display = "none";
	document.body.appendChild(inputEl);

	// Visible while the boot overlay is up; afterwards toggled with Shift+F8 (or
	// forced visible while a status message is showing).
	const overlayEl = document.getElementById("overlay");
	let forcedVisible = false;
	let statusTimer = 0;
	function syncVisibility() {
		const overlayShown = overlayEl && !overlayEl.classList.contains("hidden");
		ui.classList.toggle("hidden", !(overlayShown || forcedVisible || statusEl.textContent !== ""));
	}
	if (overlayEl) {
		new MutationObserver(syncVisibility).observe(overlayEl, { attributes: true, attributeFilter: ["class"] });
	}
	// Reserve plain F8 for the console.
	window.addEventListener("keydown", (e) => {
		if (e.shiftKey && (e.code === "F8" || e.key === "F8")) {
			e.preventDefault();
			e.stopImmediatePropagation();
			if (e.repeat) return;
			forcedVisible = !forcedVisible;
			syncVisibility();
		}
	});
	// A phone has no F8 key. Hiding the pad frees space for the file picker.
	window.addEventListener("ikemen-pad-visibility", (event) => {
		forcedVisible = !event.detail.visible;
		syncVisibility();
	});

	function showStatus(text, sticky) {
		statusEl.textContent = text;
		clearTimeout(statusTimer);
		if (!sticky) {
			statusTimer = setTimeout(() => { statusEl.textContent = ""; syncVisibility(); }, 8000);
		}
		syncVisibility();
	}

	pillEl.addEventListener("click", () => inputEl.click());
	inputEl.addEventListener("change", () => {
		if (inputEl.files && inputEl.files[0]) runAction(installBlob, inputEl.files[0]);
		inputEl.value = "";
	});
	resetEl.addEventListener("click", () => runAction(reset));

	// Wait for complete responses before reloading, even on a slow connection.
	async function updateGame() {
		showStatus("Checking for updates…", true);
		let remote = null;
		try {
			const r = await fetch("version.txt", { cache: "no-store" });
			if (r.ok) remote = (await r.text()).trim();
		} catch (e) { /* offline or stamp-less host */ }
		const local = window.__ikemenBuild || null;
		if (remote && local && remote === local) {
			showStatus("Already up to date (build " + local + ").");
			return false;
		}
		showStatus(remote && local && remote !== local
			? "Update found (" + local + " → " + remote + ") — re-downloading…"
			: "Re-downloading game files…", true);
		const assets = [location.href, "main.js", "loader.js", "fs-shim.js", "touch.js",
			"wasm_exec.js", "ikemen.wasm", "content.zip", "version.txt"];
		try {
			await Promise.all(assets.map(async (asset) => {
				const response = await fetch(asset, { cache: "reload" });
				if (asset === "version.txt" && response.status === 404) return;
				if (!response.ok) throw new Error(asset + ": HTTP " + response.status);
				await response.body.pipeTo(new WritableStream());
			}));
		} catch (e) {
			showStatus("Could not download the update. Check your connection and try again.");
			return false;
		}
		return true;
	}
	updateEl.addEventListener("click", () => runAction(updateGame));

	// Whole-page drag & drop.
	function dragHasFiles(e) {
		return e.dataTransfer && Array.from(e.dataTransfer.types || []).includes("Files");
	}
	let dragDepth = 0;
	window.addEventListener("dragenter", (e) => {
		if (!dragHasFiles(e)) return;
		e.preventDefault();
		if (ui.inert) return;
		dragDepth++;
		dropEl.classList.add("active");
	});
	window.addEventListener("dragover", (e) => {
		if (dragHasFiles(e)) e.preventDefault();
	});
	window.addEventListener("dragleave", () => {
		if (--dragDepth <= 0) {
			dragDepth = 0;
			dropEl.classList.remove("active");
		}
	});
	window.addEventListener("drop", (e) => {
		e.preventDefault();
		dragDepth = 0;
		dropEl.classList.remove("active");
		const f = e.dataTransfer && e.dataTransfer.files && e.dataTransfer.files[0];
		if (f) runAction(installBlob, f);
	});

	syncVisibility();

	window.__ikemenLoader = { applyStoredOverlay, showStatus };
})();
