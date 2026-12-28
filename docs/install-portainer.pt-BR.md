# Como instalar o Core MKT com o Portainer

*[In English](./install-portainer.md)*

Para um servidor que já tem Docker Swarm, Portainer e Traefik v3. Para um servidor limpo, use o [outro guia](./install.pt-BR.md), que não precisa de nenhum deles.

## 1. Antes de começar

- **O servidor** precisa de 1 GB de memória livre e 5 GB de disco livre. Ele baixa a imagem pronta e não constrói nada.
- **O domínio**, como `erp.exemplo.com.br`, com um registro `A` no DNS apontando para o servidor. No Cloudflare, deixe como "Somente DNS" até sair o primeiro certificado.
- **Três nomes do seu Traefik**, que estão nas labels das suas outras stacks: a rede pública, a entrada HTTPS e o emissor de certificados.
- **Um gerenciador de senhas**, ou outro lugar seguro fora do servidor.

## 2. Dar ao servidor acesso à imagem

A imagem é privada, então o servidor precisa do token de uma conta do GitHub que possa lê-la. Faça isto antes dos próximos passos.

1. No GitHub, abra [**Settings, Developer settings, Personal access tokens, Tokens (classic)**](https://github.com/settings/tokens) e crie um só com `read:packages`. O outro tipo, fine-grained, não funciona com pacotes. Dê uma data de validade e coloque um lembrete no calendário alguns dias antes.
2. No Portainer, abra **Registries**, **Add registry**, **Custom registry**. Use `GitHub` como nome e `ghcr.io` como URL, ligue **Authentication** e escreva o seu usuário do GitHub e o token.

**O token lê todos os pacotes dessa conta, então guarde no gerenciador de senhas.** Quando ele vence, o sistema continua no ar, mas o Portainer não baixa versões novas até você colocar outro token no registry.

## 3. Criar as senhas e as chaves

No terminal do servidor, com o seu domínio. O primeiro comando pede o token como senha, e o último o apaga do servidor:

```bash
docker login ghcr.io --username seu-usuario-do-github
docker run --rm ghcr.io/adrianofreires/core-mkt-private:main-operator new-env erp.exemplo.com.br
docker logout ghcr.io
```

O segundo comando mostra as variáveis da stack. **Guarde todas agora no gerenciador de senhas.** A mais importante é `VAULT_KEYS`: ela cifra os segundos fatores, e depois de restaurar um backup sem ela ninguém que tenha segundo fator consegue entrar.

Rode isso uma vez só para cada instalação. As senhas entram no banco na primeira vez que ele liga, então senhas novas não funcionam com ele.

## 4. Criar a stack

1. No Portainer, abra **Stacks**, **Add stack**, e dê o nome `core-mkt`.
2. Em **Web editor**, cole o [`deploy/stack.yaml`](../deploy/stack.yaml) inteiro.
3. Em **Environment variables**, escolha **Advanced mode** e cole as variáveis do passo 3.
4. Confira `TRAEFIK_NETWORK`, `TRAEFIK_ENTRYPOINT` e `TRAEFIK_RESOLVER`, e coloque o seu fuso horário em `TZ`, como `America/Sao_Paulo`.
5. Clique em **Deploy the stack**.

Depois de cerca de um minuto, o log do serviço `core-mkt_operator` mostra `The database is ready.` Até lá, os outros serviços podem reiniciar uma ou duas vezes.

## 5. Criar a agência

Em **Containers**, abra o que começa com `core-mkt_operator`, depois **Console** e **Connect**. Rode ali:

```bash
core-mkt agency:create --name "Minha agência" --domain erp.exemplo.com.br --owner-name "Ana" --owner-email ana@exemplo.com.br --locale pt-BR --timezone America/Sao_Paulo --currency BRL --country BR
core-mkt user:password --domain erp.exemplo.com.br --email ana@exemplo.com.br
```

O segundo comando mostra a senha do dono. Abra `https://erp.exemplo.com.br`, entre e configure o segundo fator. Antes disso, o domínio responde 404.

## 6. Ligar o envio de e-mail

Na stack, abra **Editor**, preencha as variáveis e clique em **Update the stack**. Escreva os valores sem aspas:

```bash
MAIL_MAILER=smtp
MAIL_HOST=smtp-relay.brevo.com
MAIL_PORT=587
MAIL_USERNAME=o usuário do provedor
MAIL_PASSWORD=a chave do provedor
MAIL_ENCRYPTION=starttls
MAIL_FROM_ADDRESS=nao-responda@exemplo.com.br
MAIL_FROM_NAME=Minha agência
```

Depois teste no console do `core-mkt_operator`:

```bash
core-mkt mail:test --to voce@exemplo.com.br
```

**Alguns provedores reescrevem os links para contar cliques**, e a Brevo faz isso em todos os e-mails. Os links de convite e de senha passam então pelo provedor e ficam nos registros dele. Cada um funciona uma vez só e por tempo limitado, mas quem entrar na conta do provedor pode vê-lo antes disso. Proteja essa conta com segundo fator e dê acesso a poucas pessoas. A Brevo só desliga o rastreamento em contas Enterprise. Em outro provedor, desligue no painel dele.

## Backups

O `core-mkt_operator` faz um por dia, depois das 3h no fuso horário de `TZ`, e guarda os últimos 14. Ele também faz um antes de cada versão nova mudar o banco. No console dele, `core-mkt backup` faz um agora e `core-mkt backups` mostra a lista.

**Um backup que fica só no servidor se perde junto com ele.** Os arquivos ficam em `/var/lib/docker/volumes/core-mkt_backups/_data`. Copie para outro lugar, por exemplo a partir do seu computador:

```bash
mkdir -p ~/backups-core-mkt
scp 'root@erp.exemplo.com.br:/var/lib/docker/volumes/core-mkt_backups/_data/*.dump' ~/backups-core-mkt/
```

Eles têm os dados dos seus clientes e não são cifrados, então escolha um lugar que os cifre. Ninguém avisa quando um backup falha: olhe a lista de vez em quando.

**Remover a stack mantém os dados. Remover os volumes `core-mkt_postgres_data` e `core-mkt_backups` apaga tudo.**

## Restaurar um backup

No mesmo servidor, no console do `core-mkt_operator`:

```bash
core-mkt restore core-mkt-20260131T030000.dump
```

Em um servidor novo:

1. Crie a stack com as variáveis que você guardou, em vez de criar outras. Ou, com variáveis novas, troque só `VAULT_KEYS` pela que você guardou.
2. Envie o backup, no terminal do servidor:

```bash
docker exec -i $(docker ps -q -f name=core-mkt_operator) sh -c 'cat > /backups/antigo.dump' < o-backup.dump
```

3. Rode `core-mkt restore antigo.dump` no console e aponte o DNS para o servidor novo.

O comando pede para você digitar `restore`. Antes de trocar qualquer coisa ele confere o arquivo e a chave mestra, e não muda nada se algo estiver errado. Ele guarda o que havia antes, e todos precisam entrar de novo. Um backup feito pela [outra instalação](./install.pt-BR.md) também serve aqui. Se a chave mestra se perdeu, acrescente `--lost-key` e depois rode `core-mkt user:reset-two-factor --domain erp.exemplo.com.br --email ana@exemplo.com.br` para cada pessoa que tem segundo fator.

### Testar um backup no seu computador

Um backup só vale depois de restaurado. Este teste não mexe no servidor nem no DNS. Ele precisa do Docker, de 2 GB de memória livre e das portas 80 e 443 livres. Foi testado em Linux e em um Mac com o Docker Desktop.

1. Instale uma cópia, com certificados próprios:

```bash
# O GitHub pede o usuário e um token de uma conta que possa ler o repositório.
git clone https://github.com/adrianofreires/core-mkt.git ~/core-mkt-teste
cd ~/core-mkt-teste/deploy
CADDY_OPTIONS=local_certs ./core-mkt install
```

No Mac, se ele disser que não encontra o `docker` ou o plugin Compose, abra o Docker Desktop, rode os comandos abaixo no mesmo terminal e repita o último de cima. `File exists` na resposta não é problema.

```bash
export PATH="$PATH:/Applications/Docker.app/Contents/Resources/bin"
mkdir -p ~/.docker/cli-plugins
ln -s /Applications/Docker.app/Contents/Resources/cli-plugins/docker-{compose,buildx} ~/.docker/cli-plugins/
```

2. Em `~/core-mkt-teste/deploy/.env`, troque a linha `VAULT_KEYS` pela do servidor e restaure:

```bash
./core-mkt restore ~/backups-core-mkt/core-mkt-20260131T030000.dump
```

3. Abra um Chrome separado, em que só o domínio da agência vai para o seu computador. No Mac:

```bash
open -na "Google Chrome" --args --user-data-dir=/tmp/core-mkt-teste --host-resolver-rules="MAP erp.exemplo.com.br 127.0.0.1" --ignore-certificate-errors https://erp.exemplo.com.br
```

No Linux, rode `google-chrome` com as mesmas opções. Entre com a sua senha e o código do aplicativo e procure os seus clientes. Use essa janela só para o teste, porque ela não confere certificados.

4. Feche a janela e apague a cópia, que tem os dados dos seus clientes:

```bash
docker compose down --volumes
cd ~ && rm -rf ~/core-mkt-teste /tmp/core-mkt-teste
```

## Atualizar

Na stack, abra **Editor**, ligue a opção de baixar a imagem de novo e clique em **Update the stack**. Quando as notas de uma versão disserem que o `stack.yaml` mudou, cole o novo antes. O sistema fica fora do ar por alguns segundos.

`CORE_MKT_VERSION=main`, o padrão, é o código mais recente que passou em todos os testes. Para ficar em uma versão, coloque o número dela.

### Quando a stack ainda usa a imagem pública

As instalações de antes desta mudança baixam `ghcr.io/adrianofreires/core-mkt`, que não recebe mais versões novas. Os dados ficam onde estão:

1. Faça o passo 2 deste guia.
2. Na stack, abra **Editor**, acrescente a variável `CORE_MKT_IMAGE=ghcr.io/adrianofreires/core-mkt-private`, ligue a opção de baixar a imagem de novo e clique em **Update the stack**. Se `CORE_MKT_VERSION` tiver um número, troque por `main`, porque o pacote privado só tem as versões de depois da mudança.
3. No log do `core-mkt_operator`, espere `The database is ready.` e abra o sistema.

Para voltar, apague a variável e atualize a stack. Isso só funciona enquanto nenhuma versão mais nova mudou o banco, e o `core-mkt_operator` faz um backup antes de cada uma.

## Outra agência

Acrescente o domínio dela nas duas linhas com `Host(...)` da stack, como mostra o comentário que está lá, e atualize a stack. Depois crie a agência no console.

## Quando algo dá errado

| O que você vê | O que fazer |
|---|---|
| O Portainer não consegue baixar a imagem, com `denied` ou `unauthorized` | O token do registry está errado, venceu ou não tem `read:packages`: passo 2 |
| O Portainer não consegue baixar a imagem, com `not found` | Confira `CORE_MKT_IMAGE` e `CORE_MKT_VERSION`. O servidor precisa alcançar `ghcr.io` |
| `404 page not found`, em texto puro | Vem do Traefik: confira `DOMAIN` e `TRAEFIK_NETWORK`, e espere 30 segundos depois do deploy |
| Outro 404 em todas as páginas | Nenhuma agência tem esse domínio ainda: passo 5 |
| O navegador diz que a conexão não é segura | O Traefik ainda não tem o certificado. Confira o DNS e o `TRAEFIK_RESOLVER`, e veja o log do Traefik |
| Erro 502 ou 503 | A aplicação está ligando, ou o banco ainda não está pronto. Veja os logs de `core-mkt_operator` e `core-mkt_app` |
| `password authentication failed` nos logs, o tempo todo | As variáveis não são as do primeiro deploy. Coloque aquelas de volta |
