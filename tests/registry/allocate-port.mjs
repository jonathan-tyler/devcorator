// Select an unused loopback port in the isolated development lab.
import { createServer } from 'node:net';

const server = createServer();

server.listen(0, '127.0.0.1', () => {
  console.log(server.address().port);
  server.close();
});
