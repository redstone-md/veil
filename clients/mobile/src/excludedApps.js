// Android apps that bypass the VPN: the built-in Russian app list and
// the pure helpers the settings screen and first-run prefill use.
// An app is { packageName, label }, as VeilBridge.installedApps returns.

// Popular Russian apps that should never reach their servers from the
// exit's address. Each name is the id in the app's Google Play URL, live
// or, for apps delisted from Play, in an archived copy of the listing.
// Browsers stay off the list: excluding one would send all browsing
// around the VPN.
export const RU_APPS = [
  // marketplaces and classifieds
  "ru.ozon.app.android",                     // Ozon
  "com.wildberries.ru",                      // Wildberries
  "ru.beru.android",                         // Yandex Market
  "com.avito.android",                       // Avito
  // banks and payments
  "ru.sberbankmobile",                       // SberBank Online
  "com.idamob.tinkoff.android",              // T-Bank
  "ru.vtb24.mobilebanking.android",          // VTB Online
  "ru.alfabank.mobile.android",              // Alfa-Bank
  "ru.gazprombank.android.mobilebank.app",   // Gazprombank
  "com.yandex.bank",                         // Yandex Pay
  "ru.nspk.mirpay",                          // Mir Pay
  "ru.yoo.money",                            // YooMoney
  "ru.raiffeisennews",                       // Raiffeisenbank
  "ru.rshb.dbo",                             // Rosselkhozbank
  "ru.otpbank.mobile",                       // OTP Bank
  "ru.ozon.fintech.finance",                 // Ozon Bank
  "ru.sovcomcard.halva.v1",                  // Halva
  "ru.letobank.Prometheus",                  // Leto Bank
  "ru.simpls.brs2.mobbank",                  // BCS Bank
  "ru.lewis.dbo",                            // Lewis
  // government, tax and transport
  "ru.rostel",                               // Gosuslugi
  "ru.gosuslugi.goskey",                     // Goskey
  "ru.gosuslugi.auto",                       // Gosuslugi Avto
  "ru.sigma.gisgkh",                         // GIS Housing and Utilities
  "ru.fns.lkfl",                             // Federal Tax Service, individuals
  "ru.gnivc.lkip",                           // Federal Tax Service, sole proprietors
  "com.gnivts.selfemployed",                 // My Tax (self-employed)
  "com.gnivts.ausn",                         // Simplified tax system (AUSN)
  "ru.fns.billchecker",                      // Check Receipt (FTS)
  "com.octopod.russianpost.client.android",  // Russian Post
  "ru.rzd.pass",                             // RZD
  // social, mail and video
  "com.vkontakte.android",                   // VK
  "com.vk.vkvideo",                          // VK Video
  "ru.ok.android",                           // OK
  "ru.mail.mailapp",                         // Mail.ru
  "ru.oneme.app",                            // MAX
  "ru.rutube.app",                           // Rutube
  // Yandex
  "ru.yandex.yandexmaps",                    // Yandex Maps
  "ru.yandex.yandexnavi",                    // Yandex Navigator
  "ru.yandex.taxi",                          // Yandex Go
  "ru.yandex.music",                         // Yandex Music
  "ru.yandex.disk",                          // Yandex Disk
  "ru.yandex.mail",                          // Yandex Mail
  "ru.kinopoisk",                            // Kinopoisk
  // carriers
  "ru.mts.mymts",                            // My MTS
  "ru.megafon.mlk",                          // MegaFon
  "ru.beeline.services",                     // beeline
  "ru.tele2.mytele2",                        // t2
  // maps, jobs, real estate
  "ru.dublgis.dgismobile",                   // 2GIS
  "ru.hh.android",                           // hh.ru
  "ru.cian.main",                            // Cian
];

const RU_APP_SET = new Set(RU_APPS);

// The first-run selection: the installed apps from RU_APPS.
export function prefillSelection(installed) {
  return installed.map((a) => a.packageName).filter((p) => RU_APP_SET.has(p));
}

// What the preset adds on a later start: installed RU_APPS entries not
// in `seen` get ticked once and remembered, so an app the user unticks
// is never ticked again, and one that is not installed yet is offered
// when it is. `installed` is a list of package names.
export function presetAdditions(installed, selected, seen) {
  const added = installed.filter((p) => RU_APP_SET.has(p) && !seen.includes(p));
  return { selected: [...selected, ...added], seen: [...seen, ...added] };
}

export function toggleApp(selected, packageName) {
  return selected.includes(packageName)
    ? selected.filter((p) => p !== packageName)
    : [...selected, packageName];
}

// Installed apps matching the search by label or package name, the
// apps in `pinned` first, each group by label.
export function visibleApps(installed, query, pinned) {
  const q = query.trim().toLowerCase();
  const matches = q
    ? installed.filter((a) => a.label.toLowerCase().includes(q) || a.packageName.includes(q))
    : installed;
  return [...matches].sort(
    (a, b) => pinned.has(b.packageName) - pinned.has(a.packageName) || a.label.localeCompare(b.label),
  );
}
