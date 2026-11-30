FROM archlinux:base@sha256:375a401bb3c6376b37f40b6dfa25067db37ec78d0b7af67ae6315f43a0184a9d

ENV container=docker

RUN pacman -Syu --noconfirm --needed openssh sudo \
 && pacman -Scc --noconfirm

COPY sshd-e2e.conf /etc/ssh/sshd_config.d/10-e2e.conf
RUN grep -q '^Include /etc/ssh/sshd_config.d/' /etc/ssh/sshd_config \
   || sed -i '1i Include /etc/ssh/sshd_config.d/*.conf' /etc/ssh/sshd_config \
 && ssh-keygen -A \
 && useradd --create-home --shell /bin/bash gwtester \
 && install -d -m 0700 -o gwtester -g gwtester /home/gwtester/.ssh \
 && install -d -m 0750 /etc/sudoers.d \
 && printf 'gwtester ALL=(ALL) NOPASSWD: ALL\n' > /etc/sudoers.d/gwtester \
 && chmod 0440 /etc/sudoers.d/gwtester \
 && systemctl enable sshd.service

STOPSIGNAL SIGRTMIN+3
CMD ["/usr/lib/systemd/systemd"]
