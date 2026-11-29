# simplek8s.yaml

The file `simplek8s.yaml` is a YAML document conforming to the following specification:

## Specifications

> All fields marked in italic are optional. Deprecated fields are struck through.

The file is capped at 1 MiB. It is read from a FAT partition into initramfs
memory, so the cap bounds a corrupt or hostile file, not a usage quota: a real
configuration is a few kilobytes, and it matches the 1 MiB that systemd allows
for a credential and the Kubernetes API allows for a Secret or ConfigMap.
Larger payloads belong to [external fetching](#roadmap), not to this file.

- _`version`_ (string): Default is "1", the only supported version. Any other
  version, and any unknown field, is rejected so a typo cannot silently
  produce a partial configuration. The key may be omitted: the image
  generator in `simplek8s-buildroot` writes `simplek8s.yaml` without it.
  An empty file, or one holding only comments, is a valid empty configuration
  (no users, no storage).
- _`users`_ (list of objects):
  - `name` (string): User name. Names are restricted to letters, digits,
    `_`, `-` and `.`, and may not start with `-` or `.`.
  - _`password_hash`_ (string): Default is "x".
  - **Deprecated**: ~~_`passwordHash`_~~ (string): Default is "x".
  - _`ssh_authorized_keys`_ (list of string): Default is none.
  - **Deprecated**: ~~_`sshAuthorizedKeys`_~~ (list of string): Default is none.
  - _`uid`_ (int): Default is the next unused uid (999 downwards for system
    users, 1000 upwards otherwise).
  - _`gid`_ (int): Default is the user's own group, created with the next
    unused gid, or an existing group with the same name.
  - _`groups`_ (list of string): Default is none.
  - _`system`_ (boolean): UID default value will be more or equal than 1000 if
    it is false. Default is false.
  - _`gecos`_ (string): User description. Default is empty.
- _`groups`_ (list of objects):
  - `name` (string): Group name, with the same restrictions as user names.
  - _`gid`_ (int): Group Id. Default is next unused gid.
  - _`system`_ (boolean): GID default value will be more or equal than 1000 if
    it is false. Default is false.
- _`storage`_ (object):
  - _`mounts`_ (list of objects):
    - `what` (string): Device or path. For a bind mount (`bind`/`rbind` in
      `options`) the source is a path inside the new filesystem: an absolute
      source is used as-is, and a relative source is rooted at the new
      filesystem's `/`, so `var/home` and `/var/home` mean the same location.
      Device sources (ex: `/dev/disk/by-label/var`) are opened on the host
      as-is.
    - `where` (string): Target mount point path. Absolute, without `..`;
      `/`, `/usr`, `/run`, `/dev`, `/proc` and `/sys` are reserved.
    - _`type`_ (string): Filesystem type. Default is "auto" for device
      sources; it is ignored for `bind`/`move`/`remount` operations.
    - _`options`_ (string): Comma-separated mount options in `mount(8)`/fstab
      style. Default is `"defaults"` (no-op).
      Known flags (`ro`, `rw`, `nosuid`, `nodev`, `noexec`, `bind`, `rbind`,
      `relatime`, ...) become kernel mount flags; `defaults` is accepted and
      ignored; anything else (ex: `discard`, `uid=1000`, `iocharset=utf8`) is
      passed verbatim as filesystem data. See `mount.MountFlags` in
      `pkg/linux/mount` for the full supported flag set.
    - **Deprecated**: ~~_`after`_~~ (list of string):
  - _`links`_ (list of objects):
    - _`overwrite`_ (boolean): Default is false.
    - `path` (string): Absolute, without `..`.
    - `target` (string): For a symlink (`hard: false`) it is stored verbatim,
      so a relative target is resolved by the kernel against the link's
      directory. For a hard link (`hard: true`) it is a path inside the new
      filesystem instead and must be absolute, without `..`; a relative or
      escaping target is skipped with a boot warning so one bad entry cannot
      abort the writer for the rest.
    - _`owner`_ (string): "user:group" or "uid:gid"; the group is mandatory.
      The reserved name `root` always resolves to `0:0`, even when the root
      user or group is not declared under `users`/`groups`; any other name
      must be declared. Default is the current process uid:gid.
    - _`hard`_ (boolean): Default is false.
  - _`directories`_ (list of objects):
    - _`overwrite`_ (boolean): Default is false.
    - `path` (string): Absolute, without `..`.
    - _`owner`_ (string): "user:group" or "uid:gid"; the group is mandatory.
      The reserved name `root` always resolves to `0:0`, even when it is not
      declared; any other name must be declared. Default is the current
      process uid:gid.
    - _`permissions`_ (string): Default is "0775". Special bits (`4755`,
      `2755`, `1777`) are supported.
  - _`files`_ (list of objects):
    - _`overwrite`_ (boolean): Default is false.
    - `path` (string): Absolute, without `..`.
    - _`encoding`_ (string): Default is empty.
      If it is "b64" `content` will be decoded as Base64. Any other value is
      rejected.
    - _`content`_ (string): Default is empty.
    - _`owner`_ (string): "user:group" or "uid:gid"; the group is mandatory.
      The reserved name `root` always resolves to `0:0`, even when it is not
      declared; any other name must be declared. Default is the current
      running process uid:gid.
    - _`permissions`_ (string): Default is "0664". Special bits are supported.

> `what` for bind mounts, `where`, and storage `path` values are resolved inside the
> new root. Existing symlink components are rejected so a path cannot escape to
> the initramfs filesystem before switchroot. Symlink `target` values are still
> stored verbatim as documented above.

### Minimal example

```yaml
version: "1"

users:
  - name: root
    ssh_authorized_keys:
      - ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAICOJHHXFdcBLMAviMAHgQvCuzpnLmzXxatIL6IUe7b6W salvador.joseluis@gmail.com

storage:
  mounts:
    - what: /dev/disk/by-label/var
      where: /var
```

### Full example below

```yaml
version: "1"

users:
  - name: root
    # Password will be `root`
    password_hash: \$6\$n2yzXErLUUm5/C38\$PtFZeevgw7A5LlD7J8WZlElsIl6yfpse4F6MeVx0GhIHn9WdHkVePiyd2x/kQE2UeJit.tKPn/Yez0fvL9O0K.
    ssh_authorized_keys:
      - ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAICOJHHXFdcBLMAviMAHgQvCuzpnLmzXxatIL6IUe7b6W salvador.joseluis@gmail.com
    uid: 0
    gid: 0
    groups:
      - ops
    system: false
    gecos: Super User

groups:
  - name: ops
    gid: 1
    system: true

storage:
  mounts:
    - what: /dev/disk/by-label/var
      where: /var
      type: ext4
      options: defaults

    - what: /var/home
      where: /home
      type: none
      options: bind

    - what: 10.0.0.123:/storage
      where: /mnt/storage
      type: nfs4
      options: defaults

  links:
    - overwrite: false
      path: /etc/somedir
      target: /root/somedir
      owner: root:root
      hard: false

    - overwrite: true
      # Mask `/usr/lib/systemd/network/99-dhcp.network`
      path: /etc/systemd/network/99-dhcp.network
      target: /dev/null
      owner: root:root
      hard: false

  directories:
    - overwrite: false
      path: /root/somedir
      owner: root:root
      permissions: "0770"

    - overwrite: true # Empty `/root/will_empty_dir` (mountpoints are never emptied)
      path: /root/will_empty_dir
      owner: root:root
      permissions: "0775"

  files:
    - # An example file
      overwrite: false
      path: /root/somedir/somefile
      encoding: b64 # Base64-encoded content
      # `content` will be decoded as: Hello world
      content: SGVsbG8gd29ybGQK
      owner: root:root
      permissions: "0664"

    - # Add a global executable script
      overwrite: true
      path: /usr/local/bin/hello
      encoding:
      content: |
        #!/bin/sh
        echo "Hello world"
      owner: root:root
      permissions: "0775"

    - # Configure static network address
      overwrite: false
      path: /etc/systemd/network/50-wired.network
      encoding:
      content: |
        [Match]
        Name=en*

        [Network]
        Address=192.168.1.50/24
        Gateway=192.168.1.1
        DNS=192.168.1.1
        DNS=1.1.1.1
        DNS=8.8.8.8
      owner: root:root
      permissions: "0644"
```

## Roadmap

- Support fetching external file content over HTTP/HTTPS.
- Add GPG signature verification for externally fetched content.
