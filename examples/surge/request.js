// Surge-compatible HTTP request script, executed by kaguya's selected runtime.
const options = JSON.parse($argument || "{}");
const headers = { ...$request.headers };
headers["X-Kaguya-Runtime"] = options.marker || "kaguya-" + $environment["kaguya-runtime"];
$done({ headers });
