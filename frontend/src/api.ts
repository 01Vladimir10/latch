import * as Go from '../wailsjs/go/main/App';
import type { intake, main, strength, vault } from '../wailsjs/go/models';

export type Account = main.Account;
export type Code = main.Code;
export type Preview = intake.Preview;
export type Settings = vault.Settings;
export type Prefs = main.Prefs;
export type State = main.State;
export type Strength = strength.Strength;
export type Details = vault.Details;
export type SyncStatus = Omit<main.SyncStatus, 'convertValues'>;
export type Connection = main.Connection;

// The generated scan result is a class with conversion helpers; the UI only
// ever needs its plain fields.
export type ScanResult = Pick<
  intake.Result,
  'found' | 'accounts' | 'skipped' | 'batchGot' | 'batchSize'
>;

export class ApiError extends Error {
  constructor(
    readonly code: string,
    message: string,
  ) {
    super(message);
  }
}

type Fns = typeof Go;

/** Go's bindings, with rejections turned into ApiError. */
export const api = new Proxy(Go, {
  get(target, name) {
    const fn = target[name as keyof Fns] as (...args: unknown[]) => Promise<unknown>;
    return async (...args: unknown[]) => {
      try {
        return await fn(...args);
      } catch (e) {
        const text = e instanceof Error ? e.message : String(e);
        const [, code, message] = /^([a-z-]+)\|(.*)$/s.exec(text) ?? [, 'error', text];
        throw new ApiError(code!, message!);
      }
    };
  },
}) as Fns;

export const errorText = (e: unknown) => (e instanceof Error ? e.message : String(e));
