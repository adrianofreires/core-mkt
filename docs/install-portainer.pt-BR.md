# Como instalar o Core MKT com o Portainer

*[In English](./install-portainer.md)*

Para um servidor que já tem Docker Swarm, Portainer e Traefik v3. Para um servidor limpo, use o [outro guia](./install.pt-BR.md), que não precisa de nenhum deles.

## 1. Antes de começar

- **O servidor** precisa de 1 GB de memória livre e 5 GB de disco livre. Ele baixa a imagem pronta e não constrói nada.
- **O domínio**, como `erp.exemplo.com.br`, com um registro `A` no DNS apontando para o servidor. No Cloudflare, deixe como "Somente DNS" até sair o primeiro certificado.
- **Três nomes do seu Traefik**, que estão nas labels das suas outras stacks: a rede pública, a entrada HTTPS e o emissor de certificados.
- **Um gerenciador de senhas**, ou outro lugar seguro fora do servidor.

## 2. Criar as senhas e as chaves

No terminal do servidor, com o seu domínio:

```bash
docker run --rm ghcr.io/adrianofreires/core-mkt:main-operator new-env erp.exemplo.com.br
```

O comando mostra as variáveis da stack. **Guarde todas agora no gerenciador de senhas.** A mais importante é `VAULT_KEYS`: ela cifra os segundos fatores e as senhas do cofre de acessos, e depois de restaurar um backup sem ela ninguém que tenha segundo fator consegue entrar e todas as senhas do cofre se perdem.

Rode isso uma vez só para cada instalação. As senhas entram no banco na primeira vez que ele liga, então senhas novas não funcionam com ele.

## 3. Criar a stack

1. No Portainer, abra **Stacks**, **Add stack**, e dê o nome `core-mkt`.
2. Em **Web editor**, cole o [`deploy/stack.yaml`](../deploy/stack.yaml) inteiro.
3. Em **Environment variables**, escolha **Advanced mode** e cole as variáveis do passo 2.
4. Confira `TRAEFIK_NETWORK`, `TRAEFIK_ENTRYPOINT` e `TRAEFIK_RESOLVER`, e coloque o seu fuso horário em `TZ`, como `America/Sao_Paulo`.
5. Clique em **Deploy the stack**.

Depois de cerca de um minuto, o log do serviço `core-mkt_operator` mostra `The database is ready.` Até lá, os outros serviços podem reiniciar uma ou duas vezes.

## 4. Criar a agência

Em **Containers**, abra o que começa com `core-mkt_operator`, depois **Console** e **Connect**. Rode ali:

```bash
core-mkt agency:create --name "Minha agência" --domain erp.exemplo.com.br --owner-name "Ana" --owner-email ana@exemplo.com.br --locale pt-BR --timezone America/Sao_Paulo --currency BRL --country BR
core-mkt user:password --domain erp.exemplo.com.br --email ana@exemplo.com.br
```

O segundo comando mostra a senha do dono. Abra `https://erp.exemplo.com.br`, entre e configure o segundo fator. Antes disso, o domínio responde 404.

## 5. Ligar o envio de e-mail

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

## 6. Arquivos

Os arquivos de clientes, projetos e tarefas ficam fora do servidor, em um armazenamento que fala S3. Qualquer um serve. Este exemplo usa o Cloudflare R2, em que [os primeiros 10 GB não custam nada](https://developers.cloudflare.com/r2/pricing/). Sem um armazenamento, as pessoas só conseguem acrescentar links.

1. No R2, crie um bucket só para o Core MKT. Nunca o deixe público.
2. Crie um token de API com a permissão **Object Read & Write**, só para esse bucket. Guarde as duas chaves dele no gerenciador de senhas.
3. Nas configurações do bucket, acrescente esta política de CORS, com o endereço de cada agência. Sem ela, o navegador não consegue enviar arquivos:

```json
[
  {
    "AllowedOrigins": ["https://erp.exemplo.com.br"],
    "AllowedMethods": ["PUT"],
    "AllowedHeaders": ["Content-Type"],
    "MaxAgeSeconds": 3600
  }
]
```

4. Preencha as variáveis da stack e atualize a stack:

```bash
STORAGE_ENDPOINT=https://<conta>.r2.cloudflarestorage.com
STORAGE_BUCKET=core-mkt
STORAGE_REGION=auto
STORAGE_ACCESS_KEY=a chave de acesso
STORAGE_SECRET_KEY=a chave secreta
```

5. Teste. O comando diz o que está errado:

```bash
core-mkt storage:check --origin https://erp.exemplo.com.br
```

**O backup do banco não tem os arquivos.** Para ter uma cópia deles, crie outro bucket, de preferência em outra empresa, e preencha as mesmas cinco variáveis com `STORAGE_COPY_` no lugar de `STORAGE_`. Cada arquivo novo vai também para lá, em até uma hora. Se o armazenamento principal perder arquivos, `core-mkt files:check --restore` traz de volta.

**Nunca use o bucket de um servidor em outra instalação**, como uma de teste: ela apagaria os arquivos que alguém excluiu ali, mesmo que a primeira ainda precise deles. Quem exclui um arquivo pode trazê-lo de volta por 30 dias, e só depois ele sai dos dois buckets. Por isso, um backup com mais de 30 dias pode citar arquivos que não existem mais.

Cada agência tem 10 GB, até você mudar `STORAGE_QUOTA_GB`. `0` tira o limite.

### O antivírus

Sem ele, só entram imagens (PNG, JPG, WebP e GIF), e o sistema abre cada uma para conferir. Com o ClamAV entram também documentos, vídeos e os outros tipos. Ele ocupa 1 GB de memória, e até 3 GB por um momento, cada vez que a lista de vírus muda. **Não ligue com menos de 4 GB livres**: sem memória, o servidor pode derrubar o banco.

Para ligar, acrescente estas duas variáveis na stack e atualize a stack:

```bash
ANTIVIRUS=1
CLAMAV_ADDRESS=clamav:3310
```

Ele leva alguns minutos para ficar pronto, e até lá os arquivos esperam. A lista de vírus muda sozinha, quase sempre todo dia. O `storage:check` falha quando ela tem mais de 7 dias, e as linhas do `freshclam` no log do serviço `clamav` dizem o motivo. Nenhum antivírus acha tudo: ele não substitui o cuidado com arquivos de estranhos.

## Backups

O `core-mkt_operator` faz um por dia, depois das 3h no fuso horário de `TZ`, e guarda os últimos 14. Ele também faz um antes de cada versão nova mudar o banco. No console dele, `core-mkt backup` faz um agora e `core-mkt backups` mostra a lista.

### Enviar os backups para outro lugar

**Um backup que fica só no servidor se perde junto com ele.** O sistema pode cifrar cada um e enviar para qualquer armazenamento que fale S3. Este exemplo usa o Backblaze B2, em que [os primeiros 10 GB não custam nada](https://www.backblaze.com/cloud-storage/pricing). Escolha uma empresa diferente da do servidor e da que guarda os arquivos.

1. Crie o par de chaves, no console do `core-mkt_operator`:

```bash
core-mkt backup:key
```

   **Guarde a chave privada no gerenciador de senhas, e nunca no servidor.** Sem ela ninguém abre os backups, nem você. O servidor só tem a pública, então quem o invadir não consegue ler os backups que já saíram.

2. No Backblaze, crie um bucket só para os backups: privado, com o **Object Lock** ligado. Depois, nas configurações dele, escolha 14 dias de retenção, e o modo Governance se ele perguntar: [sem um prazo ele não protege nada](https://www.backblaze.com/docs/cloud-storage-enable-and-manage-lock-features). Nesses dias, apagar um backup exige uma permissão especial. O modo Compliance é mais forte, mas ninguém consegue mudá-lo depois.
3. Nas regras de ciclo de vida (Lifecycle Settings) do bucket, esconda os arquivos depois de 30 dias e apague 1 dia depois disso. O sistema nunca apaga um backup de lá: sem essa regra, eles ficam, e custam, para sempre.
4. Crie uma chave de aplicação (Application Key) com leitura e escrita, só para esse bucket. [A chave mestra não funciona com S3](https://www.backblaze.com/apidocs/introduction-to-the-s3-compatible-api).
5. Preencha as variáveis da stack e atualize a stack:

```bash
BACKUP_PUBLIC_KEY=age1...
BACKUP_ENDPOINT=https://s3.us-west-004.backblazeb2.com
BACKUP_BUCKET=o nome do bucket
BACKUP_REGION=us-west-004
BACKUP_ACCESS_KEY=o keyID
BACKUP_SECRET_KEY=o applicationKey
BACKUP_ALERT_TO=voce@exemplo.com.br
BACKUP_ALERT_LOCALE=pt-BR
```

   A região é a que aparece no endereço que o Backblaze mostra para o bucket.

6. Teste, e envie o primeiro:

```bash
core-mkt backup:check
core-mkt backup
core-mkt backup:list
```

`BACKUP_ALERT_TO` recebe um e-mail quando um backup falha ou não sai do servidor, no máximo uma vez por dia. **Se o servidor inteiro parar, ninguém envia esse e-mail**, então olhe a lista de vez em quando. Os arquivos dos clientes não estão nesses backups: eles têm [a própria cópia](#6-arquivos).

**Depois, [guarde as chaves em dois lugares e teste se um backup volta](./backups.pt-BR.md).** Sem isso, você só supõe que tem um.

**Nunca use as configurações de um servidor em outra instalação**, como uma de teste: os backups dos dois se misturariam.

### Copiar os backups à mão

Os arquivos ficam em `/var/lib/docker/volumes/core-mkt_backups/_data`. Por exemplo, a partir do seu computador:

```bash
mkdir -p ~/backups-core-mkt
scp 'root@erp.exemplo.com.br:/var/lib/docker/volumes/core-mkt_backups/_data/*.dump' ~/backups-core-mkt/
```

Esses arquivos têm os dados dos seus clientes e não são cifrados, então escolha um lugar que os cifre.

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

   Se o backup está no armazenamento, preencha as variáveis `BACKUP_*` em vez disso e, no console do `core-mkt_operator`, rode `core-mkt backup:list` e `core-mkt fetch <nome>`, que pede a chave privada. Ele diz o nome para o próximo passo.

3. Rode `core-mkt restore antigo.dump` no console e aponte o DNS para o servidor novo.

O comando pede para você digitar `restore`. Antes de trocar qualquer coisa ele confere o arquivo e a chave mestra, e não muda nada se algo estiver errado. Ele guarda o que havia antes, e todos precisam entrar de novo. Um backup feito pela [outra instalação](./install.pt-BR.md) também serve aqui. Se a chave mestra se perdeu, acrescente `--lost-key` e depois rode `core-mkt user:reset-two-factor --domain erp.exemplo.com.br --email ana@exemplo.com.br` para cada pessoa que tem segundo fator. As senhas do cofre de acessos se perdem: escreva cada uma de novo.

### Testar um backup no seu computador

Um backup só vale depois de restaurado. Este teste não mexe no servidor nem no DNS. Ele precisa do Docker, de 2 GB de memória livre e das portas 80 e 443 livres. Foi testado em Linux e em um Mac com o Docker Desktop.

1. Instale uma cópia, com certificados próprios:

```bash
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

2. Confira que atualizar para esta versão não perde nada. Este passo não precisa da chave mestra, mostra só nomes de tabelas e números, e apaga a cópia dos dados no fim:

```bash
./core-mkt rehearse ~/backups-core-mkt/core-mkt-20260131T030000.dump
```

A penúltima linha precisa terminar em `0 changed or disappeared`, que quer dizer "0 mudaram ou sumiram". Se não terminar assim, não atualize o servidor.

3. Para também usar o sistema com esses dados, troque, em `~/core-mkt-teste/deploy/.env`, a linha `VAULT_KEYS` pela do servidor e restaure:

```bash
./core-mkt restore ~/backups-core-mkt/core-mkt-20260131T030000.dump
```

4. Abra um Chrome separado, em que só o domínio da agência vai para o seu computador. No Mac:

```bash
open -na "Google Chrome" --args --user-data-dir=/tmp/core-mkt-teste --host-resolver-rules="MAP erp.exemplo.com.br 127.0.0.1" --ignore-certificate-errors https://erp.exemplo.com.br
```

No Linux, rode `google-chrome` com as mesmas opções. Entre com a sua senha e o código do aplicativo e procure os seus clientes. Use essa janela só para o teste, porque ela não confere certificados.

5. Feche a janela e apague a cópia, que tem os dados dos seus clientes:

```bash
docker compose down --volumes
cd ~ && rm -rf ~/core-mkt-teste /tmp/core-mkt-teste
```

## Trocar a chave mestra

Troque quando alguém que não devia pode ter visto a chave, ou quando quem cuidava do servidor sair. Os segredos continuam no banco e passam para a chave nova.

1. Faça um backup e uma chave nova:

   ```bash
   core-mkt backup
   core-mkt vault:key
   ```

2. Nas variáveis da stack, coloque a chave nova primeiro em `VAULT_KEYS` e mantenha a antiga depois de uma vírgula, assim: `<nova>,<antiga>`, e atualize a stack. Os comandos rodam no console do container `operator`. Guarde o valor novo agora no gerenciador de senhas, junto do antigo.
3. Passe os segredos para a chave nova:

   ```bash
   core-mkt vault:rotate
   ```

   O comando pode parar a qualquer momento, e nada se perde: rode de novo e ele continua de onde parou.
4. Confira que o banco só precisa da chave nova:

   ```bash
   core-mkt keys
   ```

5. Só então tire a chave antiga de `VAULT_KEYS` e atualize a stack de novo.

Guarde a chave antiga no gerenciador de senhas enquanto guardar backups de antes da troca: restaurar um deles exige que ela esteja em `VAULT_KEYS`, depois da nova. **Chave nova não protege o que já vazou.** Quem tem a chave antiga e um backup antigo ainda abre as senhas daquele backup, então troque também essas senhas nos clientes.

## O cofre de acessos

Cada cliente pode ter uma aba com as senhas que a agência guarda dele, cifradas com a chave mestra. **Ele vem desligado, e ligar é uma decisão de quem responde pelo servidor.**

Em dezembro de 2026 o código do cofre passou por uma revisão de segurança feita por inteligência artificial, o mesmo tipo de ferramenta que o escreveu. A revisão não achou falha crítica nem alta, e o que achou de gravidade média foi corrigido ou reduzido na mesma versão. **Nenhuma empresa especializada o revisou**, e uma revisão como essa pode deixar passar o que uma pessoa experiente acharia. Ligar o cofre é aceitar esse risco.

Antes de ligar:

- Guarde a chave mestra longe do servidor e dos backups, e copie os backups para um lugar que os cifre. Quem tem um backup e a chave abre todas as senhas.
- Ligue o e-mail. Os donos recebem um aviso quando alguém abre senhas 40 vezes em uma hora, e cada pessoa recebe um quando a verificação em duas etapas dela é ativada ou removida.
- Coloque o número de uma versão em `CORE_MKT_VERSION`, e mude quando decidir atualizar. Com `main`, o servidor pega o código mais novo que houver cada vez que a stack atualiza.

Uma função que abre senhas só vai para quem já tem verificação em duas etapas. Cada pessoa abre senhas no máximo 200 vezes em 24 horas.

Para ligar, acrescente a variável `CLIENT_VAULT` com o valor `true` na stack e atualize a stack. Quem controla o servidor e a chave mestra consegue abrir todas as senhas, e perder a chave mestra é perder todas elas.

## O portal do cliente

O portal é onde os contatos dos clientes entram, com a senha deles, para ver o que a agência mostra. **Ele vem fechado**, e fechado todo endereço dele responde "página não encontrada". Só o abra para clientes de verdade depois que uma empresa de fora revisar a segurança do sistema e não restar falha crítica ou alta.

Para experimentar antes, use o modo de teste: só entram os e-mails que você listar. Acrescente estas variáveis na stack e atualize a stack:

```bash
CLIENT_PORTAL=test
CLIENT_PORTAL_TESTERS=teste@exemplo.com.br,outro@exemplo.com.br
```

O e-mail de teste precisa ser diferente do da equipe, porque a mesma pessoa não pode ser da equipe e contato de um cliente. Um apelido do seu e-mail, como `ana+portal@exemplo.com.br`, serve. Depois escolha em Configurações, Portal do cliente, o que os clientes podem ver, e convide o contato na página do cliente. O convite sai por e-mail, então a instalação precisa enviar e-mails. Quem você tirar da lista sai do portal na hora. `CLIENT_PORTAL=on` abre para todos os convidados, e `off` fecha.

Com o cofre também ligado, os clientes podem enviar, trocar e apagar pelo portal as senhas das contas deles, e ninguém lê uma senha de volta por lá. Ligue **Acessos** em **Configurações › Portal do cliente**. O contato precisa da verificação em duas etapas para enviar. A revisão de segurança do cofre não cobriu esta parte, então vale a mesma regra: só para testes até uma empresa de fora revisar.

O portal fica no endereço da agência, em `/portal`. Para dar a ele um endereço próprio, onde nada da equipe existe, aponte o DNS para o servidor e rode:

```bash
core-mkt agency:portal-domain --domain erp.exemplo.com.br --portal clientes.exemplo.com.br
```

Acrescente também o endereço novo nas duas regras do Traefik, como em [Outra agência](#outra-agência).

## Atualizar

Na stack, abra **Editor**, ligue a opção de baixar a imagem de novo e clique em **Update the stack**. Quando as notas de uma versão disserem que o `stack.yaml` mudou, cole o novo antes. O sistema fica fora do ar por alguns segundos.

`CORE_MKT_VERSION=main`, o padrão, é o código mais recente que passou em todos os testes. Para ficar em uma versão, coloque o número dela.

## Outra agência

Acrescente o domínio dela nas duas linhas com `Host(...)` da stack, como mostra o comentário que está lá, e atualize a stack. Depois crie a agência no console.

## O endereço real de quem assina

Um contrato guarda o endereço IP de quem assinou. Quando a prova mostra um endereço como `10.0.0.2`, o Docker Swarm o trocou antes de chegar ao Traefik, e o Core MKT não tem como descobrir o real depois. Peça a quem cuida da stack do Traefik para publicar as portas em modo `host`:

```yaml
    ports:
      - target: 443
        published: 443
        protocol: tcp
        mode: host
```

Faça o mesmo com a porta 80. Nesse modo só respondem os servidores que rodam o Traefik, então o DNS precisa apontar para um deles, e cada um roda um Traefik só. Todos os sites do servidor saem do ar por alguns segundos durante essa mudança. Depois assine um documento de teste e olhe o endereço: os que já foram guardados não mudam.

## Quando algo dá errado

| O que você vê | O que fazer |
|---|---|
| O Portainer não consegue baixar a imagem | Confira o nome e a versão em `CORE_MKT_VERSION`. O servidor precisa alcançar `ghcr.io` |
| `404 page not found`, em texto puro | Vem do Traefik: confira `DOMAIN` e `TRAEFIK_NETWORK`, e espere 30 segundos depois do deploy |
| Outro 404 em todas as páginas | Nenhuma agência tem esse domínio ainda: passo 4 |
| O navegador diz que a conexão não é segura | O Traefik ainda não tem o certificado. Confira o DNS e o `TRAEFIK_RESOLVER`, e veja o log do Traefik |
| Erro 502 ou 503 | A aplicação está ligando, ou o banco ainda não está pronto. Veja os logs de `core-mkt_operator` e `core-mkt_app` |
| `password authentication failed` nos logs, o tempo todo | As variáveis não são as do primeiro deploy. Coloque aquelas de volta |
