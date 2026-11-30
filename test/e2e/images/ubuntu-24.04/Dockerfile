FROM ubuntu:24.04@sha256:562111b88caa79c71391c0c4d3c2114a7d5c35915c20561fd893cb1e07929e6b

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
 && systemctl enable ssh.socket

STOPSIGNAL SIGRTMIN+3
CMD ["/sbin/init"]
