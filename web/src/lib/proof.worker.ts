// Solves the puzzles of a sign-in proof (internal/auth/proof.go) away from the page, which stays
// responsive. crypto.subtle is no help here: each of its calls is asynchronous and costs far more than
// the 40 bytes hashed, and plain HTTP pages do not have it.

export type ProofTask = { challenge: string; puzzles: number; bits: number };
export type ProofUpdate = { solved: number } | { solutions: number[] };

const K = new Int32Array(64);
const H0 = new Int32Array(8);
/** The constants of SHA-256: the fractional parts of the roots of the first 64 primes. */
for (let n = 2, i = 0; i < 64; n++) {
  let prime = true;
  for (let d = 2; d * d <= n && prime; d++) prime = n % d !== 0;
  if (!prime) continue;
  if (i < 8) H0[i] = (Math.sqrt(n) % 1) * 2 ** 32;
  K[i++] = (Math.cbrt(n) % 1) * 2 ** 32;
}

/** Hashes the block in w[0..15] onto state, which holds the previous blocks. */
function compress(state: Int32Array, w: Int32Array) {
  for (let i = 16; i < 64; i++) {
    const x = w[i - 15]!;
    const y = w[i - 2]!;
    w[i] =
      w[i - 16]! + w[i - 7]! +
      (((x >>> 7) | (x << 25)) ^ ((x >>> 18) | (x << 14)) ^ (x >>> 3)) +
      (((y >>> 17) | (y << 15)) ^ ((y >>> 19) | (y << 13)) ^ (y >>> 10));
  }
  let a = state[0]!, b = state[1]!, c = state[2]!, d = state[3]!, e = state[4]!, f = state[5]!, g = state[6]!, h = state[7]!;
  for (let i = 0; i < 64; i++) {
    const t1 = (h + (((e >>> 6) | (e << 26)) ^ ((e >>> 11) | (e << 21)) ^ ((e >>> 25) | (e << 7))) + ((e & f) ^ (~e & g)) + K[i]! + w[i]!) | 0;
    const t2 = ((((a >>> 2) | (a << 30)) ^ ((a >>> 13) | (a << 19)) ^ ((a >>> 22) | (a << 10))) + ((a & b) ^ (a & c) ^ (b & c))) | 0;
    h = g; g = f; f = e; e = (d + t1) | 0;
    d = c; c = b; b = a; a = (t1 + t2) | 0;
  }
  state[0]! += a; state[1]! += b; state[2]! += c; state[3]! += d;
  state[4]! += e; state[5]! += f; state[6]! += g; state[7]! += h;
}

/** SHA-256 of a short text, as eight 32-bit words. */
function digest(text: string): Int32Array {
  const bytes = new TextEncoder().encode(text);
  const padded = new DataView(new ArrayBuffer(Math.ceil((bytes.length + 9) / 64) * 64));
  bytes.forEach((b, i) => padded.setUint8(i, b));
  padded.setUint8(bytes.length, 0x80);
  padded.setUint32(padded.byteLength - 4, bytes.length * 8);
  const state = H0.slice();
  const w = new Int32Array(64);
  for (let at = 0; at < padded.byteLength; at += 64) {
    for (let i = 0; i < 16; i++) w[i] = padded.getInt32(at + i * 4);
    compress(state, w);
  }
  return state;
}

addEventListener("message", ({ data }: MessageEvent<ProofTask>) => {
  const prefix = digest(data.challenge);
  const shift = 32 - data.bits;
  const w = new Int32Array(64);
  const state = new Int32Array(8);
  const solutions: number[] = [];
  for (let puzzle = 0; puzzle < data.puzzles; puzzle++) {
    for (let counter = 0; ; counter++) {
      // 40 bytes, padded to one block: the prefix, the puzzle and the counter.
      w.set(prefix);
      w[8] = puzzle;
      w[9] = counter;
      w[10] = 0x80000000;
      w.fill(0, 11, 15);
      w[15] = 320;
      state.set(H0);
      compress(state, w);
      if (state[0]! >>> shift === 0) {
        solutions.push(counter);
        break;
      }
    }
    postMessage({ solved: puzzle + 1 } satisfies ProofUpdate);
  }
  postMessage({ solutions } satisfies ProofUpdate);
});
