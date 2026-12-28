// Store one game archive per deployment and overlay it at boot.
// Character packs without a select.def extend the default roster.
"use strict";
(() => {
	const DB_NAME = "ikemen-loader:" + new URL(".", location.href).pathname;
	const STORE = "zips";
	const KEY = "user-game";
	const MAX_BYTES = 500 * 1024 * 1024; // 500 MB cap

	// Folders that legitimately sit at the root of a content zip. A lone root
	// folder with one of these names is content, not a wrapper dir to strip.
	const CONTENT_ROOTS = new Set(["chars", "stages", "data", "font", "sound", "music", "save", "external", "modules", "video"]);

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
	async function readFileText(path) {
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
			return new TextDecoder().decode(buf.subarray(0, off));
		} finally {
			await fsCall("close", fd);
		}
	}
	async function writeFileText(path, text) {
		const data = new TextEncoder().encode(text);
		// O_WRONLY | O_CREAT | O_TRUNC
		const fd = await fsCall("open", path, 1 | 64 | 512, 0o644);
		try {
			await fsCall("write", fd, data, 0, data.length, 0);
		} finally {
			await fsCall("close", fd);
		}
	}

	// ---- zip enumeration (reuses fs-shim's central-directory parser) -------
	// mapName -> null means "list, don't extract": nothing is inflated or
	// written, we just collect the entry names.
	async function listZipEntries(bytes) {
		const names = [];
		await globalThis.mountZipBuffer(bytes, "/", {
			mapName: (n) => { names.push(n); return null; },
		});
		return names;
	}

	// ---- layout analysis ----------------------------------------------------
	function cleanName(n) {
		n = String(n).replace(/\\/g, "/").replace(/^\/+/, "");
		if (!n || n.startsWith("__MACOSX/")) return "";
		const base = n.split("/").pop();
		if (base === ".DS_Store" || base === "Thumbs.db") return "";
		return n;
	}

	// Returns { prefix, hasSelect, charLines, stageLines, fileCount }.
	// prefix is the single wrapper folder ("MyGame/") to strip, or "".
	function analyzeZip(names) {
		const entries = names.map(cleanName).filter(Boolean);
		if (entries.length === 0) throw new Error("zip contains no usable files");

		// Wrapper detection: everything under one root folder that is not
		// itself a known content dir -> strip it.
		let prefix = "";
		const firsts = new Set(entries.map((n) => n.split("/")[0]));
		if (firsts.size === 1) {
			const f = firsts.values().next().value;
			if (!CONTENT_ROOTS.has(f.toLowerCase()) && entries.some((n) => n.startsWith(f + "/"))) {
				prefix = f + "/";
			}
		}
		const stripped = entries
			.map((n) => (prefix && n.startsWith(prefix)) ? n.slice(prefix.length) : n)
			.filter(Boolean);

		const hasSelect = stripped.some((n) => /^data\/(?:.+\/)?select\.def$/i.test(n));

		// Merge-mode candidates: chars/<dir>/<file>.def and stages/<file>.def.
		const charDefs = new Map(); // dirname -> [def filenames]
		const stageLines = [];
		for (const n of stripped) {
			const parts = n.split("/");
			const l = n.toLowerCase();
			if (parts.length === 3 && l.startsWith("chars/") && l.endsWith(".def")) {
				if (!charDefs.has(parts[1])) charDefs.set(parts[1], []);
				charDefs.get(parts[1]).push(parts[2]);
			} else if (parts.length === 2 && l.startsWith("stages/") && l.endsWith(".def")) {
				stageLines.push("stages/" + parts[1]);
			}
		}
		const charLines = [];
		for (const [dir, defs] of charDefs) {
			// Prefer the .def named after the dir (the engine resolves the
			// bare dir name to it); otherwise reference the first .def.
			const own = defs.find((d) => d.toLowerCase() === dir.toLowerCase() + ".def");
			charLines.push(own ? dir : dir + "/" + defs[0]);
		}

		// Bare folder: the zip IS a char or stage dir (its root holds a .def
		// and sprite data, no chars/stages/select.def layout). Remount it
		// under chars/<name>/ or stages/ via mapTo instead of matching
		// nothing. Characters always carry state/command/anim files
		// (.cmd/.cns/.air); a .def + .sff without them is a stage.
		let mapTo = "";
		if (!hasSelect && charLines.length === 0 && stageLines.length === 0) {
			const topDefs = stripped.filter((n) => !n.includes("/") && n.toLowerCase().endsWith(".def"));
			const hasSpriteData = stripped.some((n) => /\.(sff|air)$/i.test(n));
			const looksLikeChar = stripped.some((n) => /\.(cmd|cns|air)$/i.test(n));
			if (topDefs.length > 0 && hasSpriteData) {
				if (looksLikeChar) {
					const rawName = prefix ? prefix.slice(0, -1) : topDefs[0].slice(0, -4);
					const dir = rawName.replace(/[^\w .-]+/g, "_").trim() || "customchar";
					mapTo = "chars/" + dir + "/";
					const own = topDefs.find((d) => d.toLowerCase() === (dir + ".def").toLowerCase());
					charLines.push(own ? dir : dir + "/" + topDefs[0]);
				} else {
					mapTo = "stages/";
					stageLines.push(...topDefs.map((d) => "stages/" + d));
				}
			}
		}

		return {
			prefix,
			mapTo,
			hasSelect,
			charLines,
			stageLines,
			fileCount: stripped.filter((n) => !n.endsWith("/")).length,
		};
	}

	// ---- select.def merge ---------------------------------------------------
	// Appends newLines at the end of the named section (after its last
	// non-comment entry), skipping lines whose first field already exists.
	function mergeSelectDef(text, charLines, stageLines) {
		const nl = text.includes("\r\n") ? "\r\n" : "\n";
		const lines = text.split(/\r?\n/);

		function appendToSection(section, newLines) {
			if (!newLines.length) return;
			let inSec = false;
			let insertAt = -1;
			let lastContent = -1;
			const existing = new Set();
			for (let i = 0; i < lines.length; i++) {
				const t = lines[i].trim();
				if (t.startsWith("[")) {
					if (inSec) { insertAt = i; break; }
					if (t.toLowerCase().startsWith("[" + section)) { inSec = true; insertAt = lines.length; }
					continue;
				}
				if (inSec && t && !t.startsWith(";")) {
					lastContent = i;
					existing.add(t.split(",")[0].trim().toLowerCase());
				}
			}
			if (!inSec) return; // section missing in this select.def; leave as-is
			const add = newLines.filter((l) => !existing.has(l.split(",")[0].trim().toLowerCase()));
			if (!add.length) return;
			const pos = (lastContent >= 0 && lastContent < insertAt) ? lastContent + 1 : insertAt;
			lines.splice(pos, 0, ...add);
		}

		appendToSection("characters", charLines);
		appendToSection("extrastages", stageLines);
		return lines.join(nl);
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
			const bytes = new Uint8Array(rec.buf);
			const info = analyzeZip(await listZipEntries(bytes));
			if (setStatus) setStatus("Installing " + rec.name + " — " + info.fileCount + " files…");
			const { game } = await globalThis.mountZipBuffer(bytes, "/ikemen", {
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
				const sel = await readFileText("/ikemen/data/select.def");
				await writeFileText("/ikemen/data/select.def", mergeSelectDef(sel, info.charLines, info.stageLines));
			}
			if (setStatus) setStatus("Loaded " + rec.name + " — starting engine…");
			if (setProgress) setProgress(1);
			return game;
		} catch (e) {
			// Extraction can already have changed the file tree. Only a fresh boot is safe.
			throw new Error("Could not load " + rec.name + ". Choose Reset to default game or load another ZIP. " + e.message);
		}
	}

	// ---- install / reset -----------------------------------------------------
	function fmtMB(n) { return (n / (1024 * 1024)).toFixed(1) + " MB"; }

	async function installBlob(blob) {
		const name = (blob && blob.name) || "game.zip";
		try {
			if (!blob || typeof blob.arrayBuffer !== "function") throw new Error("not a file");
			if (blob.size > MAX_BYTES) {
				showStatus("\"" + name + "\" is " + fmtMB(blob.size) + " — the limit is 500 MB.");
				return false;
			}
			const buf = await blob.arrayBuffer();
			const bytes = new Uint8Array(buf);
			if (bytes.length < 22 || bytes[0] !== 0x50 || bytes[1] !== 0x4b) {
				showStatus("\"" + name + "\" doesn't look like a zip file. Drop a .zip of MUGEN/Ikemen content.");
				return false;
			}
			// Full central-directory parse up front: rejects corrupt zips
			// before anything is persisted.
			const info = analyzeZip(await listZipEntries(bytes));
			showStatus("Installing " + name + " — " + info.fileCount + " files…", true);
			await idbPut({ name, size: bytes.length, time: Date.now(), buf });
			showStatus("Installed " + name + " (" + info.fileCount + " files) — restarting…", true);
			setTimeout(() => location.reload(), 600);
			return true;
		} catch (e) {
			console.error("loader: install failed", e);
			showStatus("Couldn't install \"" + name + "\": " + (e && e.message ? e.message : e));
			return false;
		}
	}

	async function reset() {
		try {
			await idbClear();
		} catch (e) {
			showStatus("Could not remove the installed game. Check browser storage permissions.");
			return;
		}
		location.reload();
	}

	async function getStored() {
		const rec = await idbGet();
		return rec ? { name: rec.name, size: rec.size, time: rec.time } : null;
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
	pillEl.title = "Install a zip of MUGEN/Ikemen content (F8)";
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

	async function refreshStoredUI() {
		let rec = null;
		try { rec = await getStored(); } catch (e) { /* no IndexedDB */ }
		resetEl.style.display = rec ? "inline" : "none";
		pillEl.textContent = rec ? "Load game… (current: " + rec.name + ")" : "Load game…";
	}

	pillEl.addEventListener("click", () => inputEl.click());
	inputEl.addEventListener("change", () => {
		if (inputEl.files && inputEl.files[0]) installBlob(inputEl.files[0]);
		inputEl.value = "";
	});
	resetEl.addEventListener("click", () => {
		showStatus("Removing custom game — restarting…", true);
		reset();
	});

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
			return;
		}
		location.reload();
	}
	updateEl.addEventListener("click", updateGame);

	// Whole-page drag & drop.
	function dragHasFiles(e) {
		return e.dataTransfer && Array.from(e.dataTransfer.types || []).includes("Files");
	}
	let dragDepth = 0;
	window.addEventListener("dragenter", (e) => {
		if (!dragHasFiles(e)) return;
		e.preventDefault();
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
		if (f) installBlob(f);
	});

	refreshStoredUI();
	syncVisibility();

	window.__ikemenLoader = { applyStoredOverlay, showStatus };
})();
