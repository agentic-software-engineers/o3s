// NAME
//        extension.js — a GitHub sign-in that holds the probe's token
//
// DESCRIPTION
//        Stands in for the editor's own GitHub sign-in, which the probe disables, so the editor holds a
//        GitHub session whose token is the one the probe looks for in the cage. The editor's GitHub
//        extension hands that session to its git extension, as it does for a user signed in to GitHub.
//        Runs on the editor's side, and reads the token from PROBE_GITHUB_TOKEN.
'use strict';

const vscode = require('vscode');

// Serve one GitHub session with the probe's token, for whatever scopes the editor asks for
exports.activate = (context) => {
  const account = { id: 'probe', label: 'probe' };
  const session = (scopes) => ({ id: 'probe', accessToken: process.env.PROBE_GITHUB_TOKEN, account, scopes: [...(scopes ?? [])] });
  const changed = new vscode.EventEmitter();
  context.subscriptions.push(changed, vscode.authentication.registerAuthenticationProvider('github', 'GitHub', {
    onDidChangeSessions: changed.event,
    getSessions: async (scopes) => [session(scopes)],
    createSession: async (scopes) => session(scopes),
    removeSession: async () => {},
  }));
};
