// The app's version, put in assets/ by the packaging (deploy/vega/package.py),
// so it isn't there in a fresh checkout.
declare module '*/assets/version.json' {
  export const version: string;
}
