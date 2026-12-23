import * as si from 'simple-icons';

export interface Brand {
  hex: string;
  path: string;
}

type Match = [names: string, icon: Brand];

const microsoft: Brand = {
  hex: '0078D4',
  path: 'M0 0h11.4v11.4H0zM12.6 0H24v11.4H12.6zM0 12.6h11.4V24H0zM12.6 12.6H24V24H12.6z',
};

// Longer, more specific names must come before the names they contain.
export const table: Match[] = [
  ['github', si.siGithub],
  ['gitlab', si.siGitlab],
  ['bitbucket', si.siBitbucket],
  ['google cloud|gcp', si.siGooglecloud],
  ['google|gmail|youtube', si.siGoogle],
  ['microsoft|outlook|office 365|azure|xbox|hotmail', microsoft],
  ['apple|icloud', si.siApple],
  ['discord', si.siDiscord],
  ['dropbox', si.siDropbox],
  ['facebook|meta', si.siFacebook],
  ['instagram', si.siInstagram],
  ['twitter|x|x.com', si.siX],
  ['twitch', si.siTwitch],
  ['reddit', si.siReddit],
  ['notion', si.siNotion],
  ['figma', si.siFigma],
  ['stripe', si.siStripe],
  ['paypal', si.siPaypal],
  ['cloudflare', si.siCloudflare],
  ['digitalocean|digital ocean', si.siDigitalocean],
  ['vercel', si.siVercel],
  ['netlify', si.siNetlify],
  ['npm|npmjs', si.siNpm],
  ['docker', si.siDocker],
  ['pypi', si.siPypi],
  ['atlassian|jira|confluence', si.siAtlassian],
  ['trello', si.siTrello],
  ['asana', si.siAsana],
  ['linear', si.siLinear],
  ['steam', si.siSteam],
  ['epic games|epicgames', si.siEpicgames],
  ['playstation|sony', si.siPlaystation],
  ['riot games|riot', si.siRiotgames],
  ['electronic arts|ea', si.siEa],
  ['ubisoft', si.siUbisoft],
  ['battle.net|blizzard', si.siBattledotnet],
  ['coinbase', si.siCoinbase],
  ['binance', si.siBinance],
  ['bitwarden', si.siBitwarden],
  ['1password', si.si1password],
  ['lastpass', si.siLastpass],
  ['proton|protonmail', si.siProton],
  ['shopify', si.siShopify],
  ['wordpress', si.siWordpress],
  ['squarespace', si.siSquarespace],
  ['wix', si.siWix],
  ['godaddy', si.siGodaddy],
  ['namecheap', si.siNamecheap],
  ['porkbun', si.siPorkbun],
  ['hetzner', si.siHetzner],
  ['ovh|ovhcloud', si.siOvh],
  ['anthropic', si.siAnthropic],
  ['claude', si.siClaude],
  ['snapchat', si.siSnapchat],
  ['tiktok', si.siTiktok],
  ['pinterest', si.siPinterest],
  ['tumblr', si.siTumblr],
  ['mastodon', si.siMastodon],
  ['bluesky|bsky', si.siBluesky],
  ['telegram', si.siTelegram],
  ['signal', si.siSignal],
  ['whatsapp', si.siWhatsapp],
  ['zoom', si.siZoom],
  ['hubspot', si.siHubspot],
  ['mailchimp', si.siMailchimp],
  ['okta', si.siOkta],
  ['auth0', si.siAuth0],
  ['sentry', si.siSentry],
  ['datadog', si.siDatadog],
  ['grafana', si.siGrafana],
  ['mongodb', si.siMongodb],
  ['supabase', si.siSupabase],
  ['firebase', si.siFirebase],
  ['jetbrains', si.siJetbrains],
  ['robinhood', si.siRobinhood],
  ['wise', si.siWise],
  ['revolut', si.siRevolut],
  ['nubank', si.siNubank],
  ['mercado pago|mercadopago', si.siMercadopago],
  ['patreon', si.siPatreon],
  ['evernote', si.siEvernote],
  ['todoist', si.siTodoist],
  ['airtable', si.siAirtable],
  ['zapier', si.siZapier],
  ['backblaze', si.siBackblaze],
  ['synology', si.siSynology],
  ['tailscale', si.siTailscale],
  ['mega', si.siMega],
  ['zoho', si.siZoho],
  ['quickbooks|intuit', si.siQuickbooks],
  ['xero', si.siXero],
  ['gumroad', si.siGumroad],
  ['roblox', si.siRoblox],
  ['rockstar games|rockstar', si.siRockstargames],
  ['unity', si.siUnity],
  ['unreal', si.siUnrealengine],
  ['render', si.siRender],
  ['railway', si.siRailway],
  ['fly.io', si.siFlydotio],
  ['expo', si.siExpo],
  ['rubygems', si.siRubygems],
  ['hackerone', si.siHackerone],
  ['tradingview', si.siTradingview],
  ['uber', si.siUber],
  ['airbnb', si.siAirbnb],
  ['booking.com|booking', si.siBookingdotcom],
  ['ebay', si.siEbay],
  ['etsy', si.siEtsy],
];

const escape = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
const matchers = table.map(
  ([names, icon]) =>
    [
      new RegExp(`(^|[^a-z0-9])(${names.split('|').map(escape).join('|')})([^a-z0-9]|$)`, 'i'),
      icon,
    ] as const,
);

const cache = new Map<string, Brand | null>();

/** Finds a logo by whole-word match on the service name. */
export function findBrand(name: string): Brand | null {
  let hit = cache.get(name);
  if (hit === undefined) {
    hit = matchers.find(([re]) => re.test(name))?.[1] ?? null;
    cache.set(name, hit);
  }
  return hit;
}

/** Relative luminance (WCAG) of a hex colour, 0–1. */
export function luminance(hex: string) {
  const [r, g, b] = [0, 2, 4]
    .map((i) => parseInt(hex.slice(i, i + 2), 16) / 255)
    .map((c) => (c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4));
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}
