export type UninstallRequest = Readonly<{ deleteData: boolean; skipSignOut: boolean }>;
export type UninstallResult = Readonly<{ signOutError: string; trashError: string }>;
