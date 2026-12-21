FROM archlinux:base@sha256:41533ff3bb032b592d715e3b9cb77853bb2135778af096eb618cec6e80eac08c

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
