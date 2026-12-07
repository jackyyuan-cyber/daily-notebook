import { existsSync, readFileSync } from "node:fs";
import { homedir } from "node:os";
import { join } from "node:path";
import { defineConfig } from "mygo-cli";

// Software updates (update.go, scripts/release.ts). Releases are signed with
// the key of `mygo keygen` and published to the releases/ folder of the sync
// bucket on Tencent Cloud COS, through its S3-compatible API. The bucket stays
// private: installed apps read releases/ with the sync key in their Keychain.
// Only archives signed with the private key that pairs with mygo-update.pub
// are installed.
//
// Releases go to this Mac's sync bucket, unless DN_RELEASE_BUCKET and
// DN_RELEASE_REGION say otherwise. Installed apps read releases/ of the
// bucket they sync to, so publish to the one every Mac syncs with.
const syncSettingsFile = join(homedir(), "Library", "Application Support", "Daily Notebook", "sync-settings.json");
const sync: { bucket?: string; region?: string } = existsSync(syncSettingsFile)
  ? JSON.parse(readFileSync(syncSettingsFile, "utf8"))
  : {};
const release = {
  bucket: process.env.DN_RELEASE_BUCKET || sync.bucket || "",
  region: process.env.DN_RELEASE_REGION || sync.region || "",
  prefix: "releases", // releasePrefix in update.go
};
const publicKeyFile = new URL("./mygo-update.pub", import.meta.url);
const publicKey = existsSync(publicKeyFile) ? readFileSync(publicKeyFile, "utf8").trim() : "";
const updates =
  publicKey && release.bucket && release.region
    ? {
        publicKey,
        url: `https://${release.bucket}.cos.${release.region}.myqcloud.com/${release.prefix}`,
        s3: {
          bucket: release.bucket,
          prefix: release.prefix,
          region: release.region,
          endpoint: `https://cos.${release.region}.myqcloud.com`,
          // COS takes the bucket in the host name (virtual-hosted style).
          pathStyle: false,
        },
        // Delta updates need the published manifest, which mygo build reads
        // without credentials: a private bucket refuses it. Whole archives.
        deltas: 0,
        // The signing key; MYGO_UPDATER_PRIVATE_KEY takes precedence.
        privateKey: process.env.DN_UPDATE_PRIVATE_KEY || undefined,
      }
    : undefined;

export default defineConfig({
  name: "Daily Notebook",
  identifier: "app.dailynotebook.mac",
  // Bump for every release, with a matching "## <version>" in CHANGELOG.md.
  version: "0.1.12",
  // The window is native UI (package gui); the one web page is the document
  // editor (editor/), which each editor pane shows in a web view.
  // `mygo dev` runs devCommand and loads devUrl; `mygo build` runs
  // buildCommand and embeds frontendDist (vite.config.ts builds editor/
  // into dist/) into the app.
  devUrl: "http://localhost:5173",
  devCommand: "bun run dev:web",
  buildCommand: "bun run build:web",
  frontendDist: "dist",
  bindings: "editor/src/mygo.ts",
  out: "build",
  updates,
  macos: {
    // The Apple Development certificate of this Mac (security find-identity
    // -v -p codesigning), by its SHA-1. Ad-hoc signing identifies the app by
    // the hash of its binary, so every build or update was a stranger to the
    // Keychain items it stored and macOS asked for the login password again.
    // Signed with a certificate, the app keeps its identity across builds and
    // "Always Allow" sticks.
    signingIdentity: process.env.DN_SIGNING_IDENTITY || "41C1677EB6237E0BE5F76E75388E677FA5093F16",
  },
  // Phones: `mygo dev -platform ios` and `-platform android` run the app on a
  // simulator, an emulator or a device (`mygo devices` lists them, and
  // `mygo doctor` tells what is missing). What devices and stores need:
  // ios: { team: "ABCDE12345", infoPlist: { NSCameraUsageDescription: "Scan receipts." } },
  // android: { keystore: "upload.jks", keyAlias: "upload", permissions: ["CAMERA"] },
});
