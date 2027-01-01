// main.js -- boot sequence: mount content.zip into the in-memory fs (lazily
// via its central directory when the host supports Range requests, else in
// full), prefetch the boot-critical prefixes, chdir, then instantiate and
// run ikemen.wasm.
"use strict";

// Retain recent output for the error overlay.
window.__ikemenBootLog = [];

(() => {
	const overlay = document.getElementById("overlay");
	const bar = document.getElementById("progress-bar");
	const status = document.getElementById("status");
	const errorBox = document.getElementById("error");
	const events = new AbortController();
	window.__ikemenEventSignal = events.signal;

	function setStatus(text) { status.textContent = text; }
	function setProgress(frac) { bar.style.width = Math.round(frac * 100) + "%"; }
	function showError(text) {
		if (errorBox.textContent) return;
		overlay.classList.remove("hidden");
		errorBox.style.display = "block";
		errorBox.textContent = text;
		setStatus("Game error");
	}

	window.__ikemenShowError = showError;
	document.getElementById("ikemen-canvas").addEventListener("webglcontextlost", () => {
		showError("The graphics context was lost. Reload this page to play again.");
	}, { signal: events.signal });

	function fmtMB(n) { return (n / (1024 * 1024)).toFixed(1) + " MB"; }

	// Keep the touch controls and file picker inside the fullscreen element.
	window.__ikemenToggleFullscreen = async () => {
		try {
			if (document.fullscreenElement) await document.exitFullscreen();
			else if (document.fullscreenEnabled) await document.documentElement.requestFullscreen();
		} catch (error) {
			console.warn("Fullscreen unavailable", error);
		}
	};

	async function boot() {
		if (!window.__ikemenLoader) throw new Error("Could not load the game picker. Reload this page to try again.");
		const dlProgress = (loaded, total) => {
			if (total > 0) {
				setProgress(loaded / total);
				setStatus("Downloading content… " + fmtMB(loaded) + " / " + fmtMB(total));
			} else {
				setStatus("Downloading content… " + fmtMB(loaded));
			}
		};
		// Lazy mode (default): mount only content.zip's central directory and
		// stream file bodies on demand, so chars/stages/sound download when
		// first played. ?eager=1 forces the old full download (debug/escape
		// hatch); hosts without HTTP Range support fall back to it anyway.
		let mode = "eager";
		if (new URLSearchParams(location.search).get("eager") === "1") {
			setStatus("Downloading content…");
			await mountZip("content.zip", "/ikemen", dlProgress);
			console.log("fs: eager mode forced (?eager=1)");
		} else {
			setStatus("Fetching content index…");
			const res = await mountZipIndex("content.zip", "/ikemen", { onProgress: dlProgress });
			if (res.lazy) {
				mode = "lazy";
				console.log("fs: lazy index mounted, " + res.files + " files");
			} else {
				console.log("fs: downloaded full bundle");
			}
		}

		// Mount overrides before fetching the files they replace. Videos load on first use.
		const game = await window.__ikemenLoader.applyStoredOverlay(setStatus, setProgress);
		if (mode === "lazy") {
			setProgress(0);
			setStatus("Downloading core data…");
			await prefetchLazy("/ikemen", ["data/", "font/", "external/"], (done, total) => {
				if (total > 0) {
					setProgress(done / total);
					setStatus("Downloading core data… " + fmtMB(done) + " / " + fmtMB(total));
				}
			});
			const st = globalThis.__fsLazyStats;
			console.log("fs: boot prefetch done, " + st.hydrated + "/" + st.files + " files hydrated (" + fmtMB(st.hydratedBytes) + " of " + fmtMB(st.bytes) + ")");
		}
		setProgress(1);

		// Saved progress takes precedence over the archive's initial save files.
		restoreSaves(game);
		globalThis.process.chdir("/ikemen");

		setStatus("Loading engine… (" + (mode === "lazy" ? "streaming content on demand" : "full bundle downloaded") + ")");
		const go = new Go();
		go.argv = ["ikemen"];
		const wasm = await fetch("ikemen.wasm");
		if (!wasm.ok) throw new Error("ikemen.wasm: HTTP " + wasm.status);
		// Static hosts may serve the module with a generic content type.
		const result = WebAssembly.instantiateStreaming && wasm.headers.get("Content-Type") === "application/wasm"
			? await WebAssembly.instantiateStreaming(wasm, go.importObject)
			: await WebAssembly.instantiate(await wasm.arrayBuffer(), go.importObject);

		overlay.classList.add("hidden");
		showControlsHint();
		let exitCode = 0;
		go.exit = (code) => { exitCode = code; };
		try {
			await go.run(result.instance);
		} finally {
			// Lua can exit directly, bypassing the engine's normal shutdown.
			events.abort();
			delete window.__ikemenEventSignal;
			delete window.__ikemenShowError;
			closeAudio(window.__ikemenAudioContext);
			delete window.__ikemenResumeAudio;
			delete window.__ikemenCloseAudio;
			delete window.__ikemenOpenVideo;
			delete window.__ikemenPlayVideo;
			delete window.__ikemenRumble;
			// Go 1.27's wasm_exec.js can leave a pending timer after os.Exit.
			const timers = go._scheduledTimeouts;
			if (timers instanceof Map) {
				for (const timer of timers.values()) clearTimeout(timer);
				timers.clear();
			}
		}
		const msg = "Engine exited with code " + exitCode;
		window.__ikemenBootLog.push(msg);
		if (exitCode !== 0) showError(msg + "\n\nLast output:\n" + window.__ikemenBootLog.slice(-20).join("\n"));
		else {
			overlay.classList.remove("hidden");
			setStatus("Game closed. Reload this page to play again.");
		}
	}

	// Browser promises can settle after the corresponding Go callback has been released.
	function resumeAudio() {
		const audio = window.__ikemenAudioContext;
		if (audio && (audio.state === "suspended" || audio.state === "interrupted")) {
			audio.resume().catch(() => {});
		}
	}
	function closeAudio(audio) {
		if (audio === window.__ikemenAudioContext) delete window.__ikemenAudioContext;
		if (audio && audio.state !== "closed") audio.close().catch(() => {});
	}
	window.__ikemenResumeAudio = resumeAudio;
	window.__ikemenCloseAudio = closeAudio;
	window.__ikemenOpenVideo = (data, type, loop) => {
		const video = document.createElement("video");
		video.playsInline = true;
		video.loop = loop;
		video.preload = "auto";
		video.src = URL.createObjectURL(new Blob([data], { type }));
		function close() {
			events.signal.removeEventListener("abort", close);
			video.pause();
			URL.revokeObjectURL(video.src);
			video.removeAttribute("src");
			video.load();
		}
		// A looping background can outlive the Go runtime.
		events.signal.addEventListener("abort", close);
		return { video, close };
	};
	window.__ikemenPlayVideo = async (video, blocked) => {
		try {
			await video.play();
		} catch (e) {
			if (e.name === "NotAllowedError" && !events.signal.aborted && video.hasAttribute("src")) blocked();
		}
	};
	window.__ikemenRumble = async (actuator, effect) => {
		try {
			if (effect) await actuator.playEffect?.("dual-rumble", effect);
			else await actuator.reset?.();
		} catch { /* Vibration is optional. */ }
	};
	// A touch grants user activation on release.
	window.addEventListener("pointerup", resumeAudio, { signal: events.signal });
	window.addEventListener("keydown", resumeAudio, { signal: events.signal });

	// Build stamp (written by build/wasm/build_web.sh at package time): shown in the
	// footer; loader.js "Check for updates" compares it against a fresh fetch.
	fetch("version.txt").then((r) => (r.ok ? r.text() : null)).then((t) => {
		if (!t) return;
		window.__ikemenBuild = t.trim();
		const credit = document.getElementById("credit");
		if (credit) credit.append(" · build " + window.__ikemenBuild);
	}).catch(() => { /* stamp is optional (absent on bare static hosts) */ });

	boot().catch((err) => {
		const detail = (err && err.stack) ? err.stack : String(err);
		window.__ikemenBootLog.push("BOOT-ERROR: " + detail);
		console.error(err);
		showError(detail + "\n\nLast output:\n" + window.__ikemenBootLog.slice(-20).join("\n"));
	});
})();

// Transient controls hint shown once the engine takes over; any keypress or
// 10 seconds dismisses it. Suppressed on touch devices (they get the overlay
// gamepad instead).
function showControlsHint() {
	if (window.matchMedia && window.matchMedia("(pointer: coarse)").matches) return;
	const el = document.createElement("div");
	el.textContent = "Arrows to move · Z to confirm · Enter to start · Esc to go back · Shift+F8 to load a game";
	el.style.cssText = "position:fixed;left:50%;bottom:2.2rem;transform:translateX(-50%);" +
		"background:rgba(10,10,14,.85);color:#ddd;padding:.55em 1.1em;border-radius:2em;" +
		"font:14px/1.4 system-ui,sans-serif;z-index:40;pointer-events:none;transition:opacity .6s;width:max-content;max-width:85vw;text-align:center";
	document.body.appendChild(el);
	const bye = () => {
		el.style.opacity = "0";
		setTimeout(() => el.remove(), 700);
		window.removeEventListener("keydown", bye);
	};
	window.addEventListener("keydown", bye);
	window.addEventListener("touchstart", bye, { once: true, passive: true });
	setTimeout(bye, 10000);
}
