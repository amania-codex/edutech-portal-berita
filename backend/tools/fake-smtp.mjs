// Server email tiruan untuk menguji newsletter (tidak mengirim ke mana pun).
//   node backend/tools/fake-smtp.mjs   → SMTP di localhost:2525, isi kotak masuk di http://localhost:2526/
// Alamat penerima berawalan "ditolak" dijawab 550, seperti alamat yang tidak ada.
import http from 'node:http';
import net from 'node:net';

const USER = process.env.SMTP_USER || 'redaksi@contoh.id';
const PASSWORD = process.env.SMTP_PASSWORD || 'sandi-uji';
const inbox = [];

const decode = (raw) => {
  const split = raw.indexOf('\r\n\r\n');
  const headers = Object.fromEntries([...raw.slice(0, split).matchAll(/^([\w-]+): (.*)$/gm)].map((m) => [m[1].toLowerCase(), m[2].trim()]));
  const unq = (s) => Buffer.from(s.replace(/=\r\n/g, '').replace(/=([0-9A-F]{2})/g, (_, h) => String.fromCharCode(parseInt(h, 16))), 'latin1').toString('utf8');
  const boundary = /boundary="([^"]+)"/.exec(headers['content-type'] || '')?.[1];
  const parts = raw.slice(split + 4).split(`--${boundary}`);
  const part = (type) => { const p = parts.find((x) => x.includes(type)); return p ? unq(p.slice(p.indexOf('\r\n\r\n') + 4)) : ''; };
  return { headers, text: part('text/plain'), html: part('text/html') };
};

net.createServer((sock) => {
  let buf = '', data = null, to = '', authed = false;
  const say = (s) => sock.write(s + '\r\n');
  sock.on('error', () => {});
  sock.setEncoding('latin1');
  say('220 smtp tiruan');
  sock.on('data', (chunk) => {
    buf += chunk;
    for (let i; (i = buf.indexOf('\r\n')) >= 0;) {
      const line = buf.slice(0, i); buf = buf.slice(i + 2);
      if (data !== null) {
        if (line === '.') { inbox.push({ to, ...decode(data) }); data = null; say('250 OK'); }
        else data += (line.startsWith('..') ? line.slice(1) : line) + '\r\n';
        continue;
      }
      const cmd = line.slice(0, 4).toUpperCase();
      if (cmd === 'EHLO') sock.write('250-smtp tiruan\r\n250 AUTH PLAIN\r\n');
      else if (cmd === 'AUTH') {
        const [, user, password] = Buffer.from(line.split(' ')[2] || '', 'base64').toString().split('\0');
        authed = user === USER && password === PASSWORD;
        say(authed ? '235 OK' : '535 5.7.8 Username and Password not accepted');
      } else if (cmd === 'MAIL') say(authed ? '250 OK' : '530 Authentication required');
      else if (cmd === 'RCPT') { to = /<([^>]+)>/.exec(line)?.[1] || ''; say(to.startsWith('ditolak') ? '550 5.1.1 User unknown' : '250 OK'); }
      else if (cmd === 'DATA') { data = ''; say('354 lanjut'); }
      else if (cmd === 'QUIT') { say('221 sampai jumpa'); sock.end(); }
      else say('250 OK');
    }
  });
}).listen(2525, '127.0.0.1');

http.createServer((req, res) => {
  const to = new URL(req.url, 'http://localhost').searchParams.get('to');
  res.writeHead(200, { 'Content-Type': 'application/json' });
  res.end(JSON.stringify(to ? inbox.filter((m) => m.to === to) : inbox));
}).listen(2526, '127.0.0.1', () => console.log('SMTP tiruan di localhost:2525, kotak masuk di http://localhost:2526'));
