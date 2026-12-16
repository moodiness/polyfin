import assert from 'node:assert/strict'
import { test } from 'node:test'
import { rcloneAddress, rcloneInClear, rcloneParts } from './rcloneAddress.ts'

test('an rclone folder is read over https:// at an rclones:// address, and over http:// else', () => {
  assert.equal(rcloneAddress('http://rclone:5572', '/movies'), 'rclone://rclone:5572/movies')
  assert.equal(
    rcloneAddress('https://rclone.example.com:5572/', 'movies'),
    'rclones://rclone.example.com:5572/movies',
  )
  assert.equal(
    rcloneAddress('HTTPS://rclone.example.com:5572', ''),
    'rclones://rclone.example.com:5572/',
  )
  // Without a scheme, the instance is reached over http://.
  assert.equal(
    rcloneAddress('rclone.example.com:5572', '/movies'),
    'rclone://rclone.example.com:5572/movies',
  )
  assert.deepEqual(rcloneParts('rclone://rclone:5572/movies'), {
    instance: 'http://rclone:5572',
    folder: '/movies',
  })
  assert.deepEqual(rcloneParts('rclones://rclone.example.com:5572/movies'), {
    instance: 'https://rclone.example.com:5572',
    folder: '/movies',
  })
  assert.deepEqual(rcloneParts(''), { instance: '', folder: '' })
})

test('an rclone instance is in clear over http:// outside the local network only', () => {
  for (const local of [
    'http://rclone:5572',
    'http://localhost:5572',
    'http://127.0.0.1:5572',
    'http://192.168.1.20:5572',
    'http://172.20.0.3:5572',
    'http://10.0.0.8:5572',
    'http://169.254.10.1:5572',
    'http://[::1]:5572',
    'http://[fd00::20]:5572',
    'http://[fe80::1]:5572',
    'http://nas.lan:5572',
    'http://NAS.Home.Arpa.:5572',
    'https://rclone.example.com:5572',
    'https://203.0.113.5:5572',
    '',
  ]) {
    assert.equal(rcloneInClear(local), false, local)
  }
  for (const away of [
    'http://rclone.example.com:5572',
    'rclone.example.com:5572',
    'http://203.0.113.5:5572',
    'http://172.32.0.3:5572',
    'http://[2001:db8::5]:5572',
    'http://[fd::1]:5572',
  ]) {
    assert.equal(rcloneInClear(away), true, away)
  }
})
