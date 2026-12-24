import compat from '../../../backend/packaging/release/compat.json';

/** Release version from the single source of truth used by release tooling. */
export const APP_VERSION: string = compat.release;
export const APP_VERSION_LABEL = `v${APP_VERSION}`;
