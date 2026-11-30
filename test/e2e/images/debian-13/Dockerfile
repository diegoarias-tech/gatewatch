FROM debian:13@sha256:3cda3ca472ce45507a5109c6a3907093e24d9ae67d55954c9a07a45665dafba2

ENV container=docker DEBIAN_FRONTEND=noninteractive

RUN apt-get update \
 && apt-get install -y --no-install-recommends systemd systemd-sysv openssh-server sudo ca-certificates \
 && rm -rf /var/lib/apt/lists/*

COPY sshd-e2e.conf /etc/ssh/sshd_config.d/10-e2e.conf
RUN grep -q '^Include /etc/ssh/sshd_config.d/' /etc/ssh/sshd_config \
   || sed -i '1i Include /etc/ssh/sshd_config.d/*.conf' /etc/ssh/sshd_config \
 && ssh-keygen -A \
 && useradd --create-home --shell /bin/bash gwtester \
 && install -d -m 0700 -o gwtester -g gwtester /home/gwtester/.ssh \
 && printf 'gwtester ALL=(ALL) NOPASSWD: ALL\n' > /etc/sudoers.d/gwtester \
 && chmod 0440 /etc/sudoers.d/gwtester \
 && systemctl enable ssh.service

STOPSIGNAL SIGRTMIN+3
CMD ["/sbin/init"]
