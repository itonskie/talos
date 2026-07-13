// Talos-retargeted endpoints. Upstream (techshop82) pointed these at their own
// hosts; we point the one that matters at Talos so the onboarding flow never
// leaves this box.
//
// accountEndpoints is the base the sealed engine POSTs to for its "login"
// (doCloudLogin -> accountEndpoints + "/sessions"). The engine THROWS the
// response away and then sends a hardcoded session token over BLE, so this
// only has to be a host that answers /sessions with a 2xx. We make that host
// Talos's own setup server (this same origin), so authenticate is fully local.
//
// Empty string = same-origin: the browser resolves accountEndpoints + "/sessions"
// against wherever this page was served (http://localhost:PORT over the SSH
// tunnel), which is Talos. No third-party call on the authenticate path.
let accountEndpoints = "";

// OTA is out of scope for Talos onboarding (the ticket drops the firmware
// bolt-on); left blank so nothing points at techshop82.
let otaEndpoints = "";
let apiKeys = "talos-onboarding";
let accountCreation = "";
