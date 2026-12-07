// Server Google tiruan untuk menguji "Masuk dengan Google" di CI (tanpa akun Google sungguhan).
//   node backend/tools/fake-google.mjs   → http://localhost:3999
// /auth → kembali ke redirect_uri dengan code; /token → access_token; /userinfo → profil.
// POST /set-user {email, verified, sub, name} mengatur profil yang dikembalikan berikutnya.
import http from 'node:http';

const CLIENT_ID = process.env.GOOGLE_CLIENT_ID || 'uji-client';
const SECRET = process.env.GOOGLE_CLIENT_SECRET || 'uji-rahasia';
let profile = { sub: 'google-uji-1', email: 'google-uji@contoh.id', email_verified: true, name: 'Pengguna Google Uji', picture: 'https://contoh.id/foto.png' };

http.createServer(async (req, res) => {
  const url = new URL(req.url, 'http://localhost');
  const body = await new Promise((r) => { let d = ''; req.on('data', (c) => (d += c)); req.on('end', () => r(d)); });
  const send = (status, data, headers = {}) => { res.writeHead(status, { 'Content-Type': 'application/json', ...headers }); res.end(JSON.stringify(data)); };
  if (url.pathname === '/auth') {
    const q = url.searchParams;
    if (q.get('client_id') !== CLIENT_ID || q.get('response_type') !== 'code' || !q.get('scope')?.includes('email')) return send(400, { error: 'invalid_request' });
    const back = new URL(q.get('redirect_uri'));
    back.searchParams.set('code', 'kode-uji');
    back.searchParams.set('state', q.get('state'));
    res.writeHead(302, { Location: back.toString() });
    return res.end();
  }
  if (url.pathname === '/token' && req.method === 'POST') {
    const f = new URLSearchParams(body);
    if (f.get('code') !== 'kode-uji' || f.get('client_secret') !== SECRET || f.get('client_id') !== CLIENT_ID || f.get('grant_type') !== 'authorization_code') return send(400, { error: 'invalid_grant' });
    return send(200, { access_token: 'akses-uji', token_type: 'Bearer', expires_in: 3600 });
  }
  if (url.pathname === '/userinfo') {
    if (req.headers.authorization !== 'Bearer akses-uji') return send(401, { error: 'invalid_token' });
    return send(200, profile);
  }
  if (url.pathname === '/set-user' && req.method === 'POST') {
    profile = { ...profile, ...JSON.parse(body || '{}') };
    return send(200, profile);
  }
  send(404, { error: 'not_found' });
}).listen(3999, () => console.log('Google tiruan di http://localhost:3999'));
